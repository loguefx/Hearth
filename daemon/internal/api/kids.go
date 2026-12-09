package api

// Kids profiles: the apps a child may open, Jellyfin ratings up to their age, and a daily
// watching time. A household parent PIN guards leaving a kids profile, locked profiles and
// changing things (Settings, apps, profiles) while a kids profile is in use; entering it
// unlocks those for 10 minutes.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"hearth/internal/profiles"
)

type parental struct {
	mu      sync.Mutex
	until   time.Time // unlocked until
	wrong   int       // wrong PINs in a row
	wrongAt time.Time
	warned  string // "profile/day" the 5-minute warning was shown for
	timesUp bool
	asleep  bool // last minute's bedtime state (the TV is told when it changes)
}

var errTimesUp = errors.New("times-up")

// kid is the current profile when it's a kids profile.
func (s *Server) kid() (profiles.Profile, bool) {
	p := s.Profiles.Current()
	return p, p.Kids
}

// unlocked: no kids rules apply right now to changing things (no PIN set, or it was
// entered in the last 10 minutes).
func (s *Server) unlocked() bool {
	if !s.Profiles.HasPIN() {
		return true
	}
	s.par.mu.Lock()
	defer s.par.mu.Unlock()
	return time.Now().Before(s.par.until)
}

// checkPIN verifies a PIN, slowing down guessing (30 s after 5 wrong in a row).
func (s *Server) checkPIN(pin string) (bool, string) {
	s.par.mu.Lock()
	if s.par.wrong >= 5 && time.Since(s.par.wrongAt) < 30*time.Second {
		s.par.mu.Unlock()
		return false, "Too many tries. Wait a moment."
	}
	s.par.mu.Unlock()
	good := s.Profiles.CheckPIN(pin)
	s.par.mu.Lock()
	defer s.par.mu.Unlock()
	if !good {
		s.par.wrong++
		s.par.wrongAt = time.Now()
		return false, "That's not the PIN."
	}
	s.par.wrong = 0
	return true, ""
}

func pinNeeded(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte(`{"error":"This needs the parent PIN","pin":true}`))
}

// parentGated are the changes a kids profile needs the parent PIN for.
var parentGated = []string{
	"/api/settings", "/api/apps/install", "/api/apps/uninstall", "/api/apps/order", "/api/watch/clear",
	"/api/jellyfin/login", "/api/jellyfin/logout", "/api/search/key", "/api/profiles", "/api/profiles/update",
	"/api/profiles/remove", "/api/devices/remove", "/api/display", "/api/wifi/connect", "/api/bluetooth",
	"/api/update/install", "/api/setup/start", "/api/timezone", "/api/peers/link/start", "/api/peers/link/finish",
	"/api/peers/unlink", "/api/catalog/refresh", "/api/livetv/tuner", "/api/livetv/cancel", "/api/homeassistant", "/api/ir/save",
	"/api/backup/restore", "/api/system/reset", "/api/install", "/api/shares", "/api/shares/remove", "/api/profiles/erase",
}

// parentGate refuses gated changes while a kids profile is in use and locked.
func (s *Server) parentGate(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && slices.Contains(parentGated, r.URL.Path) {
			if _, kid := s.kid(); kid && !s.unlocked() {
				pinNeeded(w)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}

// MayWatch: playback is allowed now (not past a kids profile's daily time).
func (s *Server) MayWatch() error {
	if p, kid := s.kid(); kid && (s.Profiles.Left(p.ID) == 0 || s.Profiles.Asleep(p.ID)) {
		s.Bus.Publish("timesup", nil)
		return errTimesUp
	}
	return nil
}

// appAllowed: the current profile may open app id.
func (s *Server) appAllowed(id string, name string) error {
	p, kid := s.kid()
	if !kid {
		return nil
	}
	if s.Profiles.Left(p.ID) == 0 || s.Profiles.Asleep(p.ID) {
		s.Bus.Publish("timesup", nil)
		return errTimesUp
	}
	if !slices.Contains(p.Apps, id) {
		return fmt.Errorf("%s isn't on %s's apps", name, p.Name)
	}
	return nil
}

// ratingAllowed: a Jellyfin item's rating suits the current profile.
func (s *Server) ratingAllowed(rating string) error {
	p, kid := s.kid()
	if !kid || p.MaxAge == 0 {
		return nil
	}
	if age, ok := profiles.RatingAge(rating); ok && age > p.MaxAge {
		return fmt.Errorf("%s is rated %s, not for %s's profile", "This", rating, p.Name)
	}
	return nil
}

// ---------- endpoints ----------

func (s *Server) parentUnlock(w http.ResponseWriter, r *http.Request) {
	var req struct{ PIN string }
	if !readJSON(w, r, &req) {
		return
	}
	if good, msg := s.checkPIN(req.PIN); !good {
		jsonErr(w, http.StatusForbidden, msg)
		return
	}
	s.par.mu.Lock()
	s.par.until = time.Now().Add(10 * time.Minute)
	s.par.mu.Unlock()
	ok(w)
}

// parentPIN sets, changes or removes the parent PIN (the current one is needed if set).
func (s *Server) parentPIN(w http.ResponseWriter, r *http.Request) {
	var req struct{ PIN, New string }
	if !readJSON(w, r, &req) {
		return
	}
	if s.Profiles.HasPIN() && !s.unlocked() {
		if good, msg := s.checkPIN(req.PIN); !good {
			jsonErr(w, http.StatusForbidden, msg)
			return
		}
	}
	if err := s.Profiles.SetPIN(strings.TrimSpace(req.New)); err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Bus.Publish("profiles", nil)
	ok(w)
}

func (s *Server) profileRules(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID    string
		Rules profiles.Rules
	}
	if !readJSON(w, r, &req) {
		return
	}
	if !s.unlocked() {
		pinNeeded(w)
		return
	}
	for _, id := range req.Rules.Apps {
		if _, found := s.Catalog.Get(id); !found {
			jsonErr(w, http.StatusBadRequest, "unknown app "+id)
			return
		}
	}
	if err := s.Profiles.SetRules(req.ID, req.Rules); err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Bus.Publish("profiles", nil)
	s.Bus.Publish("apps", nil)
	ok(w)
}

// parentExtend gives the kids profile in use more time today (parent PIN).
func (s *Server) parentExtend(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PIN     string
		Minutes int
	}
	if !readJSON(w, r, &req) {
		return
	}
	p, kid := s.kid()
	if !kid {
		jsonErr(w, http.StatusBadRequest, "not a kids profile")
		return
	}
	if !s.unlocked() {
		if good, msg := s.checkPIN(req.PIN); !good {
			jsonErr(w, http.StatusForbidden, msg)
			return
		}
	}
	if s.Profiles.Asleep(p.ID) {
		s.Profiles.StayUp(p.ID, time.Duration(max(5, min(req.Minutes, 240)))*time.Minute)
	} else {
		s.Profiles.Extend(p.ID, max(5, min(req.Minutes, 240)))
	}
	s.par.mu.Lock()
	s.par.timesUp = false
	s.par.mu.Unlock()
	s.Bus.Publish("profiles", nil)
	ok(w)
}

// ---------- the daily clock ----------

// RunKidsClock counts the minutes a kids profile watches (playing video or music, or an
// app open), warns 5 minutes before the end, and stops everything when time is up.
func (s *Server) RunKidsClock(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		p, kid := s.kid()
		if !kid || s.Standby() {
			continue
		}
		// Bedtime: a 10-minute warning, then everything stops until morning.
		if asleep := s.Profiles.Asleep(p.ID); asleep != s.par.asleep {
			s.par.mu.Lock()
			s.par.asleep = asleep
			s.par.mu.Unlock()
			s.Bus.Publish("profiles", nil)
		}
		if p.Bedtime != "" {
			switch m := profiles.MinutesToBedtime(p.Rules, profiles.Now()); {
			case m == 10:
				s.notice("Bedtime in 10 minutes", p.Name+"'s TV time ends at "+p.Bedtime+".")
			case s.Profiles.Asleep(p.ID) && s.watchingNow():
				s.Log.Info("kids profile: bedtime")
				s.TimesUp()
				s.Bus.Publish("profiles", nil)
				continue
			}
		}
		if p.DailyMinutes == 0 || !s.watchingNow() {
			continue
		}
		left := s.Profiles.AddMinute(p.ID)
		s.Bus.Publish("profiles", nil)
		switch {
		case left == 5:
			s.notice("5 minutes left today", p.Name+"'s watching time is nearly up.")
		case left == 0:
			s.TimesUp()
		}
	}
}

// watchingNow: video or music playing, or an app open.
func (s *Server) watchingNow() bool {
	fg := s.Launcher.Foreground()
	return s.Player.Playing() || s.MusicPlaying() || fg != "" && fg != "shell"
}

// TimesUp stops what's playing and closes apps; the TV shows "That's all for today".
func (s *Server) TimesUp() {
	s.Player.Stop()
	for _, id := range s.Launcher.Running() {
		s.Launcher.Close(id)
	}
	_ = s.Launcher.Home()
	s.Log.Info("kids profile: time is up for today")
	s.Bus.Publish("timesup", nil)
}
