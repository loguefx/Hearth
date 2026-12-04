// Package player runs mpv for native playback (Jellyfin, local files, cast video).
package player

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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
	Start      float64 // seconds
	OnProgress func(pos, dur float64, paused bool)
	OnStop     func(pos, dur float64)
}

type Player struct {
	log        *slog.Logger
	runDir     string
	fullscreen bool
	// Before is run just before mpv starts (e.g. switch sway workspace). After runs when it exits.
	Before func()
	After  func()

	mu   sync.Mutex
	cmd  *exec.Cmd
	sock string
	gen  int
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
	if req.Start > 5 {
		args = append(args, fmt.Sprintf("--start=%.0f", req.Start))
	}
	args = append(args, "--", req.URL)
	cmd := exec.Command("mpv", args...)
	p.cmd, p.sock = cmd, sock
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
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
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
		_ = cmd.Wait()
		close(done)
		os.Remove(sock)
		p.mu.Lock()
		cur := p.gen == gen
		if cur {
			p.cmd = nil
		}
		p.mu.Unlock()
		if req.OnStop != nil {
			req.OnStop(pos, dur)
		}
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
q          quit-watch-later
STOP       quit-watch-later
ENTER      script-message hearth ok
KP_ENTER   script-message hearth ok
SPACE      cycle pause
PLAYPAUSE  cycle pause
PLAY       set pause no
PAUSE      set pause yes
LEFT       repeatable script-message hearth left
RIGHT      repeatable script-message hearth right
UP         repeatable script-message hearth up
DOWN       repeatable script-message hearth down
REWIND     repeatable script-message hearth rewind
FORWARD    repeatable script-message hearth forward
MENU       script-message hearth menu
m          script-message hearth menu
NEXT       playlist-next
PREV       playlist-prev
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
