// Package player runs mpv for native playback (Jellyfin, local files, cast video).
package player

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The on-screen controls (progress bar, skipping, subtitle/audio/speed menu).
//
//go:embed hearth.lua
var osdScript []byte

type Request struct {
	URL        string
	Title      string
	Artwork    string  // shown on the phone remote's now-playing card
	Live       bool    // a TV channel (no end, no resume)
	Start      float64 // seconds
	Paused     bool    // start paused (watch together: wait for the group)
	OnProgress func(pos, dur float64, paused bool)
	OnStop     func(pos, dur float64)
	// Skip-intro / up-next information for the overlay (nil: none).
	Extras *Extras
	// OnNext plays the next episode when the up-next countdown finishes (or OK is pressed).
	OnNext func()
	// OnMove: "Move to another TV" was chosen in the menu at this position (seconds).
	OnMove func(pos float64)
	// OnMessage gets the overlay's "script-message hearth-sync …" (watch together: the
	// viewer's pause / play / seek go to the group instead of straight to the player).
	OnMessage func(args []string)
	// Options are extra mpv options for this video (watch together: live streams keep
	// their own clock so every TV can line up on it).
	Options []string
}

// Extras tell the overlay where intros and credits are and what comes next.
type Extras struct {
	Skips   []Skip  `json:"skips"`
	Credits float64 `json:"credits"` // where "Up next" appears; 0 = 25 s before the end
	Next    *Next   `json:"next,omitempty"`
	Info    *Info   `json:"info,omitempty"` // the pause screen
	Move    bool    `json:"move"`           // "Move to another TV" in the menu
	// Together: watching with others (Jellyfin SyncPlay); pause/seek go to the group.
	Together bool `json:"together"`
	// Peers: the other Hearth TVs in the house, for the overlay's Watch together menu;
	// PartyOK: what's playing can be watched together (Hearth plays it itself).
	Peers   []Peer `json:"peers,omitempty"`
	PartyOK bool   `json:"partyOk,omitempty"`
	// This TV's sleep timer: when it turns off (unix ms), or at the end of the video.
	SleepAt  int64 `json:"sleepAt,omitempty"`
	SleepEnd bool  `json:"sleepEnd,omitempty"`
}

// Peer is a linked TV, as the overlay lists it.
type Peer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Info is what the pause screen shows about the film or episode.
type Info struct {
	Title    string `json:"title"`    // the show or film
	Subtitle string `json:"subtitle"` // "S1 E3 · The Sound of Rain"
	Overview string `json:"overview"`
	Meta     string `json:"meta"` // "2026 · TV-MA"
	Cast     []Cast `json:"cast"`
}

// Cast is one actor; Face is the base path of their round photo (Face+"-120.bgra" and
// Face+"-240.bgra", written after playback starts).
type Cast struct {
	Name string `json:"name"`
	Role string `json:"role"`
	Face string `json:"face,omitempty"`
}

// RunDir is where the player keeps its files (cast photos go here too).
func (p *Player) RunDir() string { return p.runDir }

type Skip struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Label string  `json:"label"`
}

type Next struct {
	Title    string `json:"title"`    // "The Sound of Rain"
	Subtitle string `json:"subtitle"` // "S1 E2"
}

// Exit codes the overlay uses: play the next episode now; move to another TV.
const (
	exitNext = 42
	exitMove = 43
)

type Player struct {
	log        *slog.Logger
	runDir     string
	fullscreen bool
	// Before is run just before mpv starts (e.g. switch sway workspace). After runs when it exits.
	Before func()
	After  func()
	// OnHang is told when mpv stopped answering and was closed.
	OnHang func()
	// Match suits the TV to the video once mpv knows it (frame rate; hdr = PQ or HLG) and
	// returns what puts the TV back afterwards. HDRHint asks mpv to signal HDR to the screen.
	Match   func(fps float64, hdr bool) (restore func())
	HDRHint func() bool
	// Allow can refuse to play (a kids profile's time is up).
	Allow func() error
	// Args adds options for this video (e.g. surround passthrough).
	Args func() []string
	// Decorate adds to every video's overlay information (the linked TVs); Messages gets
	// the overlay's requests when the video has no handler of its own.
	Decorate func(title string, e *Extras)
	Messages func(args []string)

	mu   sync.Mutex
	cmd  *exec.Cmd
	sock string
	gen  int
	req  Request // what's playing
	// The last start, so a double press (or impatient clicks while mpv opens) doesn't restart it.
	lastURL   string
	lastStart time.Time
}

func New(log *slog.Logger, runDir string, fullscreen bool) *Player {
	return &Player{log: log.With("component", "player"), runDir: runDir, fullscreen: fullscreen}
}

func Available() bool { _, err := exec.LookPath("mpv"); return err == nil }

func (p *Player) Playing() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cmd != nil
}

// Play stops anything already playing and starts req.
func (p *Player) Play(req Request) error {
	if !Available() {
		return fmt.Errorf("mpv is not installed")
	}
	if p.Allow != nil {
		if err := p.Allow(); err != nil {
			return err
		}
	}
	p.mu.Lock()
	repeat := p.cmd != nil && req.URL == p.lastURL && time.Since(p.lastStart) < 3*time.Second
	p.lastURL, p.lastStart = req.URL, time.Now()
	p.mu.Unlock()
	if repeat {
		return nil // already starting this one
	}
	p.Stop()
	if err := os.MkdirAll(p.runDir, 0o700); err != nil {
		return err
	}
	conf, err := p.writeConfig()
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.gen++
	gen := p.gen
	sock := filepath.Join(p.runDir, "mpv-"+strconv.Itoa(gen)+".sock")
	args := []string{
		"--no-terminal", "--force-window=immediate", "--keep-open=no",
		"--hwdec=auto-safe", "--vo=gpu-next",
		"--input-ipc-server=" + sock,
		"--include=" + conf,
		"--title=" + req.Title, "--force-media-title=" + req.Title,
		"--wayland-app-id=sb-player",
	}
	if p.fullscreen {
		args = append(args, "--fs")
	}
	if p.Args != nil {
		args = append(args, p.Args()...)
	}
	if p.HDRHint != nil && p.HDRHint() {
		args = append(args, "--target-colorspace-hint=yes")
	}
	if req.Paused {
		args = append(args, "--pause")
	}
	if req.Paused && req.Start > 0 { // a group needs the exact moment
		args = append(args, fmt.Sprintf("--start=%.3f", req.Start))
	} else if req.Start > 5 {
		args = append(args, fmt.Sprintf("--start=%.0f", req.Start))
	}
	args = append(args, req.Options...)
	info := filepath.Join(p.runDir, "extras-"+strconv.Itoa(gen)+".json")
	if p.Decorate != nil {
		if req.Extras == nil {
			req.Extras = &Extras{}
		}
		p.Decorate(req.Title, req.Extras)
	}
	if req.OnMessage == nil {
		req.OnMessage = p.Messages
	}
	if req.Extras != nil {
		if b, err := json.Marshal(req.Extras); err == nil && os.WriteFile(info, b, 0o600) == nil {
			args = append(args, "--script-opts-append=hearth-extras="+info)
		}
	}
	args = append(args, "--", req.URL)
	cmd := exec.Command("mpv", args...)
	p.cmd, p.sock, p.req = cmd, sock, req
	p.mu.Unlock()

	if p.Before != nil {
		p.Before()
	}
	if err := cmd.Start(); err != nil {
		p.mu.Lock()
		p.cmd = nil
		p.mu.Unlock()
		return err
	}
	p.log.Info("playing", "title", req.Title)

	var pos, dur float64
	var paused bool
	done := make(chan struct{})
	if req.OnMessage != nil {
		go p.listen(sock, done, req.OnMessage)
	}
	// Once the video's frame rate is known, suit the TV to it (put back when mpv exits).
	var restoreMu sync.Mutex
	restore := func() {}
	if p.Match != nil {
		go func() {
			for i := 0; i < 60; i++ { // up to 15 s for the stream to open
				select {
				case <-done:
					return
				case <-time.After(250 * time.Millisecond):
				}
				fps := 0.0
				for _, prop := range []string{"container-fps", "estimated-vf-fps"} {
					if v, err := p.get(sock, prop); err == nil {
						if f, ok := v.(float64); ok && f > 0 {
							fps = f
							break
						}
					}
				}
				if fps == 0 {
					continue
				}
				hdr := false
				if v, err := p.get(sock, "video-params/gamma"); err == nil {
					g, _ := v.(string)
					hdr = g == "pq" || g == "hlg"
				}
				r := p.Match(fps, hdr)
				restoreMu.Lock()
				select {
				case <-done: // finished meanwhile
					restoreMu.Unlock()
					r()
					return
				default:
				}
				restore = r
				restoreMu.Unlock()
				return
			}
		}()
	}
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		misses := 0
		for {
			select {
			case <-done:
				return
			case <-t.C:
				// mpv answers on its control socket even while buffering; four missed
				// answers in a row (20 s) means it's stuck: close it so the TV isn't frozen.
				if _, err := p.get(sock, "mpv-version"); err != nil {
					if misses++; misses >= 4 {
						p.log.Warn("mpv stopped responding; closing it")
						_ = cmd.Process.Kill()
						if p.OnHang != nil {
							p.OnHang()
						}
						return
					}
					continue
				}
				misses = 0
				if v, err := p.get(sock, "time-pos"); err == nil {
					pos = v.(float64)
				}
				if v, err := p.get(sock, "duration"); err == nil {
					dur = v.(float64)
				}
				if v, err := p.get(sock, "pause"); err == nil {
					paused, _ = v.(bool)
				}
				if req.OnProgress != nil && dur > 0 {
					req.OnProgress(pos, dur, paused)
				}
			}
		}
	}()
	go func() {
		err := cmd.Wait()
		restoreMu.Lock()
		close(done)
		r := restore
		restoreMu.Unlock()
		r() // the TV's usual mode again
		os.Remove(sock)
		os.Remove(info)
		// A clean exit (code 0) is the video playing to its end; Back, Stop and Hearth
		// closing it exit with 4. The last position read may be a few seconds old.
		if err == nil && dur > 0 {
			pos = dur
		}
		var ee *exec.ExitError
		next := errors.As(err, &ee) && ee.ExitCode() == exitNext && req.OnNext != nil
		if errors.As(err, &ee) && ee.ExitCode() == exitMove && req.OnMove != nil {
			if b, err := os.ReadFile(info + ".move"); err == nil {
				pos, _ = strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
			}
			os.Remove(info + ".move")
			defer req.OnMove(pos)
		}
		p.mu.Lock()
		if p.gen == gen {
			p.cmd = nil
		}
		p.mu.Unlock()
		if req.OnStop != nil {
			if next && dur > 0 {
				pos = dur // went on to the next episode: this one counts as watched
			}
			req.OnStop(pos, dur)
		}
		if next {
			req.OnNext() // starts the next mpv straight away: no flash of Home in between
		}
		p.mu.Lock()
		cur := p.gen == gen
		p.mu.Unlock()
		if cur && p.After != nil {
			p.After()
		}
	}()
	return nil
}

func (p *Player) Stop() {
	p.mu.Lock()
	cmd := p.cmd
	p.cmd = nil
	p.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Signal(os.Interrupt)
	}
}

// Command sends a raw mpv command, e.g. Command("set_property", "pause", true).
func (p *Player) Command(args ...any) error {
	p.mu.Lock()
	sock, playing := p.sock, p.cmd != nil
	p.mu.Unlock()
	if !playing {
		return fmt.Errorf("nothing playing")
	}
	_, err := p.call(sock, args...)
	return err
}

// NowPlaying is what the player is showing, read live from mpv.
type NowPlaying struct {
	Title    string  `json:"title"`
	Artwork  string  `json:"artwork,omitempty"`
	Position float64 `json:"position"`
	Duration float64 `json:"duration"`
	Paused   bool    `json:"paused"`
	Live     bool    `json:"live,omitempty"`
}

// Now reports what's playing, or false when nothing is.
func (p *Player) Now() (NowPlaying, bool) {
	p.mu.Lock()
	cmd, sock, req := p.cmd, p.sock, p.req
	p.mu.Unlock()
	if cmd == nil {
		return NowPlaying{}, false
	}
	n := NowPlaying{Title: req.Title, Artwork: req.Artwork, Live: req.Live}
	if v, err := p.get(sock, "time-pos"); err == nil {
		n.Position, _ = v.(float64)
	}
	if v, err := p.get(sock, "duration"); err == nil {
		n.Duration, _ = v.(float64)
	}
	if v, err := p.get(sock, "pause"); err == nil {
		n.Paused, _ = v.(bool)
	}
	return n, true
}

// Get reads one mpv property of what's playing.
func (p *Player) Get(prop string) (any, error) {
	p.mu.Lock()
	sock, playing := p.sock, p.cmd != nil
	p.mu.Unlock()
	if !playing {
		return nil, fmt.Errorf("nothing playing")
	}
	return p.get(sock, prop)
}

func (p *Player) Pause() error { return p.Command("set_property", "pause", true) }

func (p *Player) get(sock, prop string) (any, error) {
	v, err := p.call(sock, "get_property", prop)
	if err != nil {
		return nil, err
	}
	if v == nil {
		return nil, fmt.Errorf("no value")
	}
	return v, nil
}

func (p *Player) call(sock string, args ...any) (any, error) {
	c, err := net.DialTimeout("unix", sock, time.Second)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	b, _ := json.Marshal(map[string]any{"command": args, "request_id": 1})
	if _, err := c.Write(append(b, '\n')); err != nil {
		return nil, err
	}
	sc := bufio.NewScanner(c)
	for sc.Scan() {
		var r struct {
			Data      any    `json:"data"`
			Error     string `json:"error"`
			RequestID *int   `json:"request_id"`
		}
		if json.Unmarshal(sc.Bytes(), &r) != nil || r.RequestID == nil {
			continue // an event line
		}
		if r.Error != "success" {
			return nil, fmt.Errorf("mpv: %s", r.Error)
		}
		return r.Data, nil
	}
	return nil, fmt.Errorf("mpv: no reply")
}

// writeConfig writes the mpv config that makes it behave like part of Hearth.
func (p *Player) writeConfig() (string, error) {
	inputConf := filepath.Join(p.runDir, "input.conf")
	mpvConf := filepath.Join(p.runDir, "mpv.conf")
	script := filepath.Join(p.runDir, "hearth.lua")
	// Remote buttons go to the overlay script, which draws its own Chromecast-style controls.
	input := `# Hearth remote mapping
ESC        script-message hearth back
BS         script-message hearth back
Back       script-message hearth back
q          quit-watch-later 4
STOP       quit-watch-later 4
ENTER      script-message hearth ok
KP_ENTER   script-message hearth ok
SPACE      script-message hearth playpause
PLAYPAUSE  script-message hearth playpause
PLAY       script-message hearth play
PAUSE      script-message hearth pause
LEFT       repeatable script-message hearth left
RIGHT      repeatable script-message hearth right
UP         repeatable script-message hearth up
DOWN       repeatable script-message hearth down
REWIND     repeatable script-message hearth rewind
FORWARD    repeatable script-message hearth forward
MENU       script-message hearth menu
m          script-message hearth menu
NEXT       playlist-next
PREV       script-message hearth replay
r          script-message hearth replay
`
	conf := fmt.Sprintf(`input-conf=%s
input-default-bindings=no
osc=no
script=%s
osd-bar=no
osd-on-seek=no
osd-font="Inter"
osd-font-size=36
osd-color="#F2F3F5"
osd-border-size=0
osd-shadow-offset=1
sub-font="Inter"
sub-font-size=44
sub-border-size=2.5
sub-shadow-offset=1
cursor-autohide=500
background-color="#0E0F12"
`, inputConf, script)
	if err := os.WriteFile(script, osdScript, 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(inputConf, []byte(input), 0o644); err != nil {
		return "", err
	}
	return mpvConf, os.WriteFile(mpvConf, []byte(conf), 0o644)
}

// listen follows mpv's events on its control socket and passes on the overlay's
// "hearth-sync" messages (mpv sends script-messages to every connected client).
func (p *Player) listen(sock string, done <-chan struct{}, on func([]string)) {
	var c net.Conn
	for i := 0; i < 50; i++ { // mpv creates the socket a moment after starting
		var err error
		if c, err = net.DialTimeout("unix", sock, time.Second); err == nil {
			break
		}
		select {
		case <-done:
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
	if c == nil {
		return
	}
	defer c.Close()
	go func() { <-done; c.Close() }()
	sc := bufio.NewScanner(c)
	for sc.Scan() {
		var ev struct {
			Event string   `json:"event"`
			Args  []string `json:"args"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) == nil && ev.Event == "client-message" && len(ev.Args) > 1 && ev.Args[0] == "hearth-sync" {
			on(ev.Args[1:])
		}
	}
}
