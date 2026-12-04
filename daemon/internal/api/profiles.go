package api

// Hearth profiles ("Who's watching?"): Hearth's own users, separate from any app's
// accounts. Switching swaps Continue watching, the web apps' sign-ins and the linked
// Jellyfin login.

import (
	"errors"
	"net/http"
	"slices"

	"hearth/internal/config"
	"hearth/internal/profiles"
)

func (s *Server) profileList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"current": s.Profiles.Current().ID, "profiles": s.Profiles.List(), "colors": profiles.Colors,
		"pin": s.Profiles.HasPIN(), "unlocked": s.Profiles.HasPIN() && s.unlocked()})
}

func (s *Server) profileAdd(w http.ResponseWriter, r *http.Request) {
	var req struct{ Name, Color string }
	if !readJSON(w, r, &req) {
		return
	}
	if req.Color != "" && !slices.Contains(profiles.Colors, req.Color) {
		req.Color = ""
	}
	p, err := s.Profiles.Add(req.Name, req.Color)
	if err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Bus.Publish("profiles", nil)
	s.Changed()
	writeJSON(w, profiles.Public{ID: p.ID, Name: p.Name, Color: p.Color})
}

func (s *Server) profileUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct{ ID, Name, Color string }
	if !readJSON(w, r, &req) {
		return
	}
	if req.Color != "" && !slices.Contains(profiles.Colors, req.Color) {
		jsonErr(w, http.StatusBadRequest, "unknown colour")
		return
	}
	if err := s.Profiles.Update(req.ID, req.Name, req.Color); err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Bus.Publish("profiles", nil)
	s.Changed()
	ok(w)
}

func (s *Server) profileRemove(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.Profiles.Remove(req.ID); err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Bus.Publish("profiles", nil)
	s.Changed()
	ok(w)
}

func (s *Server) profileSwitch(w http.ResponseWriter, r *http.Request) {
	var req struct{ ID, PIN string }
	if !readJSON(w, r, &req) {
		return
	}
	// A locked profile, or leaving a kids profile for one that isn't, needs the parent PIN.
	next, found := s.Profiles.Get(req.ID)
	if cur := s.Profiles.Current(); found && next.ID != cur.ID && (next.Locked || cur.Kids && !next.Kids) && !s.unlocked() {
		if req.PIN == "" {
			pinNeeded(w)
			return
		}
		if good, msg := s.checkPIN(req.PIN); !good {
			jsonErr(w, http.StatusForbidden, msg)
			return
		}
	}
	if err := s.SwitchProfile(req.ID); err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ok(w)
}

// SwitchProfile makes id the person using the TV. What the previous person had open
// (apps, the player) closes; their Jellyfin login is put away with their profile.
func (s *Server) SwitchProfile(id string) error {
	s.profileMu.Lock()
	defer s.profileMu.Unlock()
	next, found := s.Profiles.Get(id)
	if !found {
		return errNoProfile
	}
	cur := s.Profiles.Current()
	if cur.ID == id {
		return nil
	}
	s.Player.Stop()
	s.Launcher.SetAppData(s.Profiles.AppData(id))
	// The current profile's Jellyfin login lives in the settings; swap it.
	s.Profiles.SetJellyfin(cur.ID, s.Settings.Get().Jellyfin)
	if _, err := s.Settings.Update(func(st *config.Settings) error { st.Jellyfin = next.Jellyfin; return nil }); err != nil {
		return err
	}
	s.Profiles.SetJellyfin(id, config.Jellyfin{}) // now held by the settings
	s.Watch.Switch(s.Profiles.WatchFile(id))
	s.Profiles.SetCurrent(id)
	_ = s.Launcher.Home()
	s.Log.Info("profile switched", "to", next.Name)
	s.Bus.Publish("profiles", nil)
	s.Bus.Publish("state", nil)
	s.Bus.Publish("continue", nil)
	return nil
}

var errNoProfile = errors.New("no such profile")
