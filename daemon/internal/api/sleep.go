package api

// Sleep timer: this TV turns itself off after a while, or at the end of what's playing.
// Each TV has its own: in a Watch together party the bedroom can sleep while the living
// room carries on. A minute before, it says so; then the sound fades out, the TV leaves the
// party (or stops) and goes to standby.

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type sleepState struct {
	mu      sync.Mutex
	at      time.Time // when it turns off (zero: no timer)
	episode bool      // at the end of what's playing
	timer   *time.Timer
	warn    *time.Timer
}

// SleepInfo: when this TV turns off (unix ms, 0 = no timer) and whether it's "at the end".
func (s *Server) SleepInfo() (atMs int64, episode bool) {
	s.slp.mu.Lock()
	defer s.slp.mu.Unlock()
	if !s.slp.at.IsZero() {
		atMs = s.slp.at.UnixMilli()
	}
	return atMs, s.slp.episode
}

// SetSleep sets this TV's timer: minutes from now, or at the end of what's playing (episode),
// or off (0, false).
func (s *Server) SetSleep(minutes int, episode bool) {
	s.slp.mu.Lock()
	if s.slp.timer != nil {
		s.slp.timer.Stop()
	}
	if s.slp.warn != nil {
		s.slp.warn.Stop()
	}
	s.slp.at, s.slp.episode, s.slp.timer, s.slp.warn = time.Time{}, episode, nil, nil
	if minutes > 0 {
		d := time.Duration(minutes) * time.Minute
		s.slp.at = time.Now().Add(d)
		s.slp.timer = time.AfterFunc(d, func() { s.sleepNow("timer") })
		if d > time.Minute {
			s.slp.warn = time.AfterFunc(d-time.Minute, func() {
				s.say("Turning off in 1 minute")
			})
		}
	}
	s.slp.mu.Unlock()
	s.Bus.Publish("sleep", nil)
	s.reportSleep()
	if s.Player != nil && s.Player.Playing() { // the overlay's menu shows it
		at, _ := s.SleepInfo()
		end := ""
		if episode {
			end = "end"
		}
		_ = s.Player.Command("script-message", "hearth-sleep", strconv.FormatInt(at, 10), end)
	}
	switch {
	case minutes > 0:
		s.say("Sleep timer: " + itoa(minutes) + " min")
	case episode:
		s.say("Turns off at the end")
	default:
		s.say("Sleep timer off")
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

var errNotLinked = errors.New("That TV isn't linked")

// say: a short message on the TV (the player's overlay while something plays, else a toast).
func (s *Server) say(text string) {
	if s.Player != nil && s.Player.Playing() && s.Player.Command("script-message", "hearth-say", text) == nil {
		return
	}
	s.toast(text, "")
}

// sleepNow: fade out, leave the party (or stop), standby.
func (s *Server) sleepNow(why string) {
	s.slp.mu.Lock()
	s.slp.at, s.slp.episode, s.slp.timer, s.slp.warn = time.Time{}, false, nil, nil
	s.slp.mu.Unlock()
	s.Log.Info("sleep timer: turning off", "why", why)
	s.fadeOut(3 * time.Second)
	if s.inParty() {
		s.leaveParty()
	} else if s.Player.Playing() {
		s.Player.Stop()
	}
	s.Bus.Publish("sleep", nil)
	s.reportSleep()
	go s.EnterStandby("sleep timer")
}

// fadeOut turns the player's sound down to nothing over d (it's put back for next time by
// the next video's own volume).
func (s *Server) fadeOut(d time.Duration) {
	if s.Player == nil || !s.Player.Playing() {
		return
	}
	var vol float64
	if err := s.playerGet("volume", &vol); err != nil || vol <= 0 {
		return
	}
	const steps = 15
	for i := steps - 1; i >= 0; i-- {
		_ = s.Player.Command("set_property", "volume", vol*float64(i)/steps)
		time.Sleep(d / steps)
	}
}

// PlaybackEnded: the player closed. "At the end" sleep timers fire here.
func (s *Server) PlaybackEnded() {
	s.slp.mu.Lock()
	episode := s.slp.episode
	s.slp.mu.Unlock()
	if episode {
		go s.sleepNow("end of the video")
	}
}

// sleepWantsStop: "at the end" is set (up next must not start the next episode).
func (s *Server) sleepWantsStop() bool {
	s.slp.mu.Lock()
	defer s.slp.mu.Unlock()
	return s.slp.episode
}

// reportSleep tells the party when this TV turns off (for every TV's and phone's list).
func (s *Server) reportSleep() {
	at, ep := s.SleepInfo()
	s.pt.mu.Lock()
	h, f := s.pt.host, s.pt.follow
	if h != nil {
		for i := range h.view.Members {
			if h.view.Members[i].ID == s.Peers.Self() {
				h.view.Members[i].SleepAt, h.view.Members[i].SleepEnd = at, ep
			}
		}
		s.publishLocked()
	}
	s.pt.mu.Unlock()
	if h == nil && f != nil && f.base != "" {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_, _ = s.Peers.Call(ctx, f.base, f.token, "POST", "/api/party/report",
				map[string]any{"member": s.Peers.Self(), "sleepAt": at, "sleepEnd": ep}, nil)
		}()
	}
}

type sleepReq struct {
	Minutes int  `json:"minutes"`
	End     bool `json:"end"` // at the end of what's playing
}

// sleepAPI: GET this TV's timer; POST {minutes} or {end: true} or {} (off).
func (s *Server) sleepAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var req sleepReq
		if !readJSON(w, r, &req) {
			return
		}
		s.SetSleep(max(0, min(600, req.Minutes)), req.End && req.Minutes <= 0)
	}
	at, ep := s.SleepInfo()
	writeJSON(w, map[string]any{"at": at, "end": ep})
}

// setMemberSleep: a TV's sleep timer, set from any TV or phone in the party.
func (s *Server) setMemberSleep(ctx context.Context, member string, req sleepReq) error {
	if member == s.Peers.Self() {
		s.SetSleep(req.Minutes, req.End)
		return nil
	}
	s.pt.mu.Lock()
	hosting := s.pt.host != nil
	s.pt.mu.Unlock()
	if !hosting {
		return s.forwardToHost(ctx, "/api/party/switch", map[string]any{"member": member, "sleep": req.Minutes, "sleepEnd": req.End})
	}
	p, ok := s.Peers.Get(member)
	if !ok {
		return errNotLinked
	}
	c, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := s.Peers.Call(c, p.URL, p.Token, "POST", "/api/sleep", req, nil)
	return err
}

// fireplaceAPI: the fireplace on this TV now (everywhere: on every linked TV too). The
// flames come from the clock, so every room shows the same fire.
func (s *Server) fireplaceAPI(w http.ResponseWriter, r *http.Request) {
	var req struct {
		On         bool `json:"on"`
		Everywhere bool `json:"everywhere"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.On {
		s.wakeTV()
	}
	s.Bus.Publish("fireplace", map[string]bool{"on": req.On})
	if req.Everywhere {
		for _, p := range s.Peers.List() {
			go func(base, token string) {
				ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
				defer cancel()
				_, _ = s.Peers.Call(ctx, base, token, "POST", "/api/fireplace", map[string]bool{"on": req.On}, nil)
			}(p.URL, p.Token)
		}
	}
	ok(w)
}
