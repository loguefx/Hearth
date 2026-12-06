package api

// Instant-on standby: instead of switching off, Hearth pauses everything and turns the
// screen output off. Waking (the TV coming on, any remote / phone / controller press, a
// cast) brings it back in about a second, exactly where it was. PCs can also go into deep
// sleep (suspend to RAM) after a while in standby; the Raspberry Pi has no suspend.

import (
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"hearth/internal/input"
)

type standby struct {
	mu       sync.Mutex
	on       bool
	since    time.Time
	active   time.Time // last time someone used the TV
	sleeping bool      // deep sleep requested
}

// CanDeepSleep: suspend to RAM works here (PCs; not the Raspberry Pi).
func CanDeepSleep() bool {
	if b, err := os.ReadFile("/proc/device-tree/model"); err == nil && strings.Contains(string(b), "Raspberry Pi") {
		return false
	}
	b, err := os.ReadFile("/sys/power/state")
	return err == nil && strings.Contains(string(b), "mem")
}

// Standby reports whether Hearth is resting.
func (s *Server) Standby() bool {
	s.sb.mu.Lock()
	defer s.sb.mu.Unlock()
	return s.sb.on
}

// Active notes that someone is using the TV (for "sleep when idle").
func (s *Server) Active() {
	s.sb.mu.Lock()
	s.sb.active = time.Now()
	s.sb.mu.Unlock()
}

// EnterStandby pauses everything and turns the screen off.
func (s *Server) EnterStandby(reason string) {
	s.sb.mu.Lock()
	if s.sb.on {
		s.sb.mu.Unlock()
		return
	}
	s.sb.on, s.sb.since = true, time.Now()
	s.sb.mu.Unlock()
	s.Log.Info("standby", "reason", reason)
	if s.inParty() { // this TV stops watching; the others carry on (a host keeps serving them)
		s.leaveParty()
	}
	_ = s.Player.Pause()
	if s.Keyboard != nil {
		_ = s.Keyboard.Tap(input.KEY_PAUSE) // web apps, through Media Session
	}
	s.Bus.Publish("standby", reason)
	time.Sleep(300 * time.Millisecond) // let the interface draw its black frame first
	_ = s.Launcher.Screen(false)
}

// Wake brings Hearth back. fromTV: the TV itself came on (so don't switch it on again).
func (s *Server) Wake(reason string, fromTV bool) {
	s.Active()
	s.sb.mu.Lock()
	was := s.sb.on
	s.sb.on, s.sb.sleeping = false, false
	s.sb.mu.Unlock()
	if !was {
		return
	}
	s.Log.Info("waking", "reason", reason)
	_ = s.Launcher.Screen(true)
	s.Bus.Publish("wake", reason)
	if !fromTV {
		s.wakeTV()
	}
}

// RunStandby: sleep when idle, deep sleep after a while in standby, and notice waking up
// from deep sleep (the wall clock jumps while the monotonic one stood still).
func (s *Server) RunStandby(stop <-chan struct{}) {
	s.Active()
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	lastWall, lastMono := time.Now().Round(0), time.Now()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		now := time.Now()
		if jump := now.Round(0).Sub(lastWall) - now.Sub(lastMono); jump > 20*time.Second {
			s.Wake("woke from deep sleep", false)
		}
		lastWall, lastMono = now.Round(0), now
		if s.Dev {
			continue
		}
		st := s.Settings.Get().Standby
		s.sb.mu.Lock()
		on, since, active, sleeping := s.sb.on, s.sb.since, s.sb.active, s.sb.sleeping
		s.sb.mu.Unlock()
		switch {
		case !on && st.IdleHours > 0 && now.Sub(active) > time.Duration(st.IdleHours)*time.Hour &&
			!s.Player.Playing() && s.Launcher.Foreground() == "shell":
			go s.EnterStandby("idle")
		case on && !sleeping && st.DeepMins > 0 && now.Sub(since) > time.Duration(st.DeepMins)*time.Minute && CanDeepSleep():
			s.sb.mu.Lock()
			s.sb.sleeping = true
			s.sb.mu.Unlock()
			s.Log.Info("deep sleep")
			_ = exec.Command("systemctl", "suspend").Run()
		}
	}
}

// standbyAPI: POST {"action":"sleep"|"wake"}; GET the state.
func (s *Server) standbyAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, map[string]any{"standby": s.Standby(), "deepSleep": CanDeepSleep()})
		return
	}
	var req struct{ Action string }
	if !readJSON(w, r, &req) {
		return
	}
	switch req.Action {
	case "sleep":
		go s.EnterStandby("asked")
	case "wake":
		s.Wake("key press", false)
	case "active":
		s.Active()
	default:
		jsonErr(w, http.StatusBadRequest, "unknown action")
		return
	}
	ok(w)
}
