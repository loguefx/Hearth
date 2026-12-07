package cast

// AirPlay video and screen mirroring: iPhones, iPads and Macs can mirror their screen to the
// TV and send videos (and music). The protocol work is done by UxPlay (the standard
// open-source AirPlay mirroring receiver); Hearth runs it in the TV's session, keeps its
// name in step with the TV's, and notices when someone starts and stops (UxPlay's log), so
// the TV wakes and anything playing pauses. Its window opens full-screen over Hearth (the
// sway rules) and closes when the phone stops. When UxPlay is installed it is the TV's
// AirPlay receiver (music too); shairport-sync is the fallback.

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Mirror keeps one UxPlay running while AirPlay is switched on.
type Mirror struct {
	Log     *slog.Logger
	Name    func() string
	Enabled func() bool
	OnStart func() // someone started mirroring / sending
	OnStop  func()
}

// MirrorAvailable: UxPlay is installed (it is on the device images).
func MirrorAvailable() bool {
	_, err := exec.LookPath("uxplay")
	return err == nil
}

// MirrorArgs are UxPlay's options: the TV's name as is, full-screen, YouTube videos sent
// from the iPhone app (HLS), the sound through the TV's own sound session, and the
// hardware video decoder where there is one (Raspberry Pi 4).
func MirrorArgs(name string, v4l2 bool) []string {
	args := []string{"-n", name, "-nh", "-fs", "-hls", "-reset", "5", "-as", "pulsesink"}
	if v4l2 {
		args = append(args, "-v4l2")
	}
	return args
}

var (
	acceptedRe = regexp.MustCompile(`Accepted \S+ client on socket (\d+)`)
	closedRe   = regexp.MustCompile(`Connection closed for socket (\d+)`)
)

// Run keeps UxPlay matching the settings until ctx ends.
func (m *Mirror) Run(ctx context.Context) {
	if !MirrorAvailable() {
		m.Log.Info("AirPlay mirroring receiver not installed")
		return
	}
	_, err := os.Stat("/dev/video10") // the Pi 4's H.264 decoder
	v4l2 := err == nil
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
		if m.Enabled() {
			want = strings.TrimSpace(m.Name())
		}
		if cmd != nil {
			select {
			case <-exited:
				m.Log.Warn("AirPlay mirroring receiver exited; restarting", "in", backoff)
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
				c := exec.Command("uxplay", MirrorArgs(want, v4l2)...)
				out, _ := c.StdoutPipe()
				c.Stderr = c.Stdout
				if err := c.Start(); err != nil {
					m.Log.Warn("AirPlay mirroring receiver didn't start", "err", err)
				} else {
					cmd, running, exited = c, want, make(chan struct{})
					done := exited
					go m.watch(out)
					go func() { _ = c.Wait(); close(done) }()
					m.Log.Info("AirPlay mirroring on", "name", want)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

// watch follows UxPlay's log: a device's first connection starts a session, the last one
// closing ends it.
func (m *Mirror) watch(out io.Reader) {
	var mu sync.Mutex
	open := map[string]bool{}
	var endTimer *time.Timer
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		line := sc.Text()
		if a := acceptedRe.FindStringSubmatch(line); a != nil {
			mu.Lock()
			first := len(open) == 0
			open[a[1]] = true
			if endTimer != nil {
				endTimer.Stop()
				endTimer = nil
				first = false // (a reconnect within the grace period)
			}
			mu.Unlock()
			if first && m.OnStart != nil {
				m.OnStart()
			}
		} else if c := closedRe.FindStringSubmatch(line); c != nil {
			mu.Lock()
			delete(open, c[1])
			if len(open) == 0 && endTimer == nil {
				endTimer = time.AfterFunc(3*time.Second, func() { // (sockets close one by one)
					mu.Lock()
					endTimer = nil
					still := len(open) > 0
					mu.Unlock()
					if !still && m.OnStop != nil {
						m.OnStop()
					}
				})
			}
			mu.Unlock()
		}
	}
}
