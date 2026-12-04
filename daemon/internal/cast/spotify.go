package cast

// Spotify Connect: the TV shows up in the Spotify app's device list ("Living Room"), like a
// Chromecast or a smart speaker. librespot does the protocol; Hearth runs it in the TV's own
// sound session, named after the TV, and shows what's playing. Needs Spotify Premium.

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type Spotify struct {
	Log     *slog.Logger
	RunDir  string
	Cache   string // where librespot keeps its device credentials
	Name    func() string
	Enabled func() bool
	// OnEvent is the command librespot runs for each playback event (hearthd -event spotify);
	// it reaches Hearth through its API.
	OnEvent []string
}

// SpotifyAvailable reports whether the receiver is installed (it is on the device images).
func SpotifyAvailable() bool {
	_, err := exec.LookPath("librespot")
	return err == nil
}

// args is librespot's command line for the TV named name.
func (s *Spotify) args(name, hook string) []string {
	return []string{
		"--name", name, "--device-type", "tv", "--backend", "pulseaudio",
		"--bitrate", "320", "--enable-volume-normalisation", "--initial-volume", "70",
		"--system-cache", s.Cache, "--disable-audio-cache", "--onevent", hook, "--quiet",
	}
}

// Run keeps librespot matching the settings until ctx ends.
func (s *Spotify) Run(ctx context.Context) {
	if !SpotifyAvailable() {
		s.Log.Info("Spotify Connect receiver not installed")
		return
	}
	_ = os.MkdirAll(s.Cache, 0o700)
	_ = os.MkdirAll(s.RunDir, 0o700)
	// librespot runs one program (no arguments) per event: a tiny script calling hearthd.
	hook := filepath.Join(s.RunDir, "spotify-event")
	quoted := make([]string, len(s.OnEvent))
	for i, a := range s.OnEvent {
		quoted[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	_ = os.WriteFile(hook, []byte("#!/bin/sh\nexec "+strings.Join(quoted, " ")+"\n"), 0o700)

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
		if s.Enabled() {
			want = strings.TrimSpace(s.Name())
		}
		if cmd != nil {
			select {
			case <-exited:
				s.Log.Warn("Spotify Connect receiver exited; restarting", "in", backoff)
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
				c := exec.Command("librespot", s.args(want, hook)...)
				c.Stdout, c.Stderr = io.Discard, os.Stderr
				if err := c.Start(); err == nil {
					cmd, running, exited = c, want, make(chan struct{})
					go func(c *exec.Cmd, done chan struct{}) { _ = c.Wait(); close(done) }(c, exited)
					s.Log.Info("Spotify Connect on", "name", want)
				} else {
					s.Log.Warn("Spotify Connect failed to start", "err", err)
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
