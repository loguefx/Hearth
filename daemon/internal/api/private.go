package api

// Private listening: the TV's sound plays on a phone (with headphones) instead of the TV.
// While someone listens, everything that makes sound is moved to a silent virtual output
// whose sound is streamed to the phone as raw 48 kHz stereo; when the last phone stops,
// the sound goes back to the TV.

import (
	"context"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const privateSink = "hearth_private"

type privateListen struct {
	mu        sync.Mutex
	listeners map[chan []byte]bool
	rec       *exec.Cmd
	module    string // the virtual output's module id
	previous  string // the output to go back to
	stopTimer *time.Timer
}

// PrivateListening: a phone is listening (sound isn't on the TV now).
func (s *Server) PrivateListening() bool {
	s.pl.mu.Lock()
	defer s.pl.mu.Unlock()
	return s.pl.rec != nil
}

func pactl(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "pactl", args...).Output()
	return strings.TrimSpace(string(out)), err
}

// moveAll sends every playing sound to sink.
func moveAll(sink string) {
	out, _ := pactl("list", "short", "sink-inputs")
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) > 0 {
			_, _ = pactl("move-sink-input", f[0], sink)
		}
	}
}

// startPrivate (with s.pl.mu held) moves the sound off the TV and starts the recording.
func (s *Server) startPrivate() error {
	prev, err := pactl("get-default-sink")
	if err != nil {
		return err
	}
	mod, err := pactl("load-module", "module-null-sink", "sink_name="+privateSink,
		"sink_properties=device.description=Phone", "rate=48000", "channels=2")
	if err != nil {
		return err
	}
	rec := exec.Command("parec", "-d", privateSink+".monitor", "--format=s16le", "--rate=48000",
		"--channels=2", "--latency-msec=20", "--raw")
	out, err := rec.StdoutPipe()
	if err == nil {
		err = rec.Start()
	}
	if err != nil {
		_, _ = pactl("unload-module", mod)
		return err
	}
	_, _ = pactl("set-default-sink", privateSink)
	moveAll(privateSink)
	s.pl.rec, s.pl.module, s.pl.previous = rec, mod, prev
	_ = s.Player.Command("ao-reload") // a surround passthrough stream can't move: reopen it as PCM
	go func() {
		buf := make([]byte, 48000*4/50) // 20 ms
		for {
			n, err := io.ReadFull(out, buf)
			if n > 0 {
				chunk := append([]byte(nil), buf[:n]...)
				s.pl.mu.Lock()
				for ch := range s.pl.listeners {
					select {
					case ch <- chunk:
					default: // a slow phone skips sound rather than holding up the others
					}
				}
				s.pl.mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	s.Log.Info("private listening on")
	s.Bus.Publish("private", true)
	return nil
}

// stopPrivate (with s.pl.mu held) puts the sound back on the TV.
func (s *Server) stopPrivate() {
	if s.pl.rec == nil {
		return
	}
	_ = s.pl.rec.Process.Kill()
	_ = s.pl.rec.Wait()
	if s.pl.previous != "" {
		_, _ = pactl("set-default-sink", s.pl.previous)
		moveAll(s.pl.previous)
	}
	_, _ = pactl("unload-module", s.pl.module)
	s.pl.rec, s.pl.module = nil, ""
	_ = s.Player.Command("ao-reload") // passthrough again where it was on
	s.Log.Info("private listening off")
	s.Bus.Publish("private", false)
}

// listen streams the TV's sound: raw signed 16-bit little-endian, 48 kHz, stereo.
func (s *Server) listen(w http.ResponseWriter, r *http.Request) {
	if s.Dev {
		jsonErr(w, http.StatusConflict, "Private listening works on the TV itself, not in development mode")
		return
	}
	ch := make(chan []byte, 50) // up to 1 s queued
	s.pl.mu.Lock()
	if s.pl.stopTimer != nil {
		s.pl.stopTimer.Stop()
		s.pl.stopTimer = nil
	}
	if s.pl.rec == nil {
		if err := s.startPrivate(); err != nil {
			s.pl.mu.Unlock()
			jsonErr(w, http.StatusServiceUnavailable, "Couldn't capture the TV's sound: "+err.Error())
			return
		}
	}
	if s.pl.listeners == nil {
		s.pl.listeners = map[chan []byte]bool{}
	}
	s.pl.listeners[ch] = true
	s.pl.mu.Unlock()
	defer func() {
		s.pl.mu.Lock()
		delete(s.pl.listeners, ch)
		if len(s.pl.listeners) == 0 {
			// A moment's grace: a phone reconnecting doesn't blast the TV in between.
			s.pl.stopTimer = time.AfterFunc(2*time.Second, func() {
				s.pl.mu.Lock()
				defer s.pl.mu.Unlock()
				if len(s.pl.listeners) == 0 {
					s.stopPrivate()
				}
			})
		}
		s.pl.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "audio/L16; rate=48000; channels=2")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	fl, _ := w.(http.Flusher)
	for {
		select {
		case <-r.Context().Done():
			return
		case b := <-ch:
			if _, err := w.Write(b); err != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
		}
	}
}

// listenStop: the TV's Settings (or anyone) puts the sound back on the TV now.
func (s *Server) listenStop(w http.ResponseWriter, r *http.Request) {
	s.pl.mu.Lock()
	for ch := range s.pl.listeners {
		delete(s.pl.listeners, ch)
	}
	s.stopPrivate()
	s.pl.mu.Unlock()
	ok(w)
}

// CleanupPrivate removes a virtual output left over from before a restart (sound returns
// to the TV).
func CleanupPrivate() {
	out, _ := pactl("list", "short", "modules")
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) > 0 && strings.Contains(line, "sink_name="+privateSink) {
			_, _ = pactl("unload-module", f[0])
		}
	}
}
