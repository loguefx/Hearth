package cast

// AirPlay audio: iPhones, iPads and Macs see the TV as an AirPlay speaker. The protocol
// work is done by shairport-sync (the standard open-source receiver); Hearth runs it in
// the TV's own sound session, keeps its name in step with the TV's, and shows what's
// playing from its metadata stream.

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

// AirPlay keeps one shairport-sync running while AirPlay is switched on.
type AirPlay struct {
	Log     *slog.Logger
	RunDir  string
	Name    func() string
	Enabled func() bool
	// OnStart: a device started playing (its name, e.g. "Sam's iPhone").
	OnStart func(device string)
	OnStop  func()
	// OnTrack: song details arrived.
	OnTrack func(title, artist, album string)
}

// AirPlayAvailable reports whether the receiver is installed (it is on the device image).
func AirPlayAvailable() bool {
	_, err := exec.LookPath("shairport-sync")
	return err == nil
}

func quote(s string) string {
	s = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", " ").Replace(s)
	return `"` + s + `"`
}

// config is shairport-sync's settings file (libconfig syntax).
func (a *AirPlay) config(name, pipe string) string {
	return fmt.Sprintf(`general = {
  name = %s;
  output_backend = "pa";
  interpolation = "soxr";
};
metadata = {
  enabled = "yes";
  include_cover_art = "no";
  pipe_name = %s;
};
pa = {
  application_name = "AirPlay";
};
`, quote(name), quote(pipe))
}

// Run keeps the receiver matching the settings until ctx ends.
func (a *AirPlay) Run(ctx context.Context) {
	if !AirPlayAvailable() {
		a.Log.Info("AirPlay receiver not installed")
		return
	}
	pipe := filepath.Join(a.RunDir, "airplay-metadata")
	_ = os.MkdirAll(a.RunDir, 0o700)
	_ = os.Remove(pipe)
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		a.Log.Warn("AirPlay metadata unavailable", "err", err)
	}
	go a.readMetadata(ctx, pipe)

	var cmd *exec.Cmd
	var exited chan struct{}
	running := ""
	stop := func() {
		if cmd != nil {
			_ = cmd.Process.Signal(syscall.SIGTERM)
			select {
			case <-exited:
			case <-time.After(3 * time.Second):
				_ = cmd.Process.Kill()
				<-exited
			}
			cmd = nil
		}
	}
	defer stop()
	backoff := 2 * time.Second
	for {
		want := ""
		if a.Enabled() {
			want = strings.TrimSpace(a.Name())
		}
		if cmd != nil {
			select {
			case <-exited: // it stopped by itself: start again after a pause
				a.Log.Warn("AirPlay receiver exited; restarting", "in", backoff)
				cmd, running = nil, ""
				time.Sleep(backoff)
				backoff = min(backoff*2, time.Minute)
			default:
			}
		}
		if want != running {
			stop()
			running = ""
			if want != "" {
				conf := filepath.Join(a.RunDir, "shairport-sync.conf")
				if err := os.WriteFile(conf, []byte(a.config(want, pipe)), 0o600); err == nil {
					c := exec.Command("shairport-sync", "-c", conf)
					c.Stdout, c.Stderr = io.Discard, os.Stderr
					if err := c.Start(); err == nil {
						cmd, running, exited = c, want, make(chan struct{})
						go func(c *exec.Cmd, done chan struct{}) { _ = c.Wait(); close(done) }(c, exited)
						a.Log.Info("AirPlay receiver on", "name", want)
					} else {
						a.Log.Warn("AirPlay receiver failed to start", "err", err)
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

var metaItem = regexp.MustCompile(`(?s)<item><type>([0-9a-f]{8})</type><code>([0-9a-f]{8})</code><length>\d+</length>(?:\s*<data encoding="base64">\s*(.*?)</data>)?</item>`)

// metaEvent is one decoded metadata item: type and code as 4-letter strings.
type metaEvent struct{ typ, code, data string }

func parseMeta(item string) (metaEvent, bool) {
	m := metaItem.FindStringSubmatch(item)
	if m == nil {
		return metaEvent{}, false
	}
	t, _ := hex.DecodeString(m[1])
	c, _ := hex.DecodeString(m[2])
	d, _ := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(m[3]), ""))
	return metaEvent{string(t), string(c), string(d)}, true
}

// readMetadata follows shairport-sync's metadata pipe: who is playing and which song.
func (a *AirPlay) readMetadata(ctx context.Context, pipe string) {
	var title, artist, album string
	for ctx.Err() == nil {
		f, err := os.Open(pipe) // blocks until shairport-sync opens it for writing
		if err != nil {
			return
		}
		r := bufio.NewReader(f)
		var buf strings.Builder
		for {
			line, err := r.ReadString('\n')
			buf.WriteString(line)
			if strings.Contains(buf.String(), "</item>") {
				ev, ok := parseMeta(strings.TrimSpace(buf.String()))
				buf.Reset()
				if ok {
					switch ev.typ + "/" + ev.code {
					case "ssnc/snam":
						if a.OnStart != nil {
							a.OnStart(ev.data)
						}
					case "ssnc/pend":
						title, artist, album = "", "", ""
						if a.OnStop != nil {
							a.OnStop()
						}
					case "core/minm":
						title = ev.data
					case "core/asar":
						artist = ev.data
					case "core/asal":
						album = ev.data
					case "ssnc/mden": // end of a song's details
						if title != "" && a.OnTrack != nil {
							a.OnTrack(title, artist, album)
						}
					}
				}
			}
			if err != nil {
				break
			}
		}
		f.Close()
	}
}
