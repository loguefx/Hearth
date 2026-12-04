package api

// Hearth apps: web apps that use window.hearth (provided by the companion extension) to fit
// into Hearth: who's watching, Continue watching on Home, Hearth's own player, toasts, and
// going Home. Calls come through the extension (its key) with the page's host; only an
// installed app whose manifest asked for the permission gets an answer. See docs/apps.md.

import (
	"net/http"
	"net/url"
	"slices"
	"strings"

	"hearth/internal/catalog"
	"hearth/internal/player"
	"hearth/internal/watch"
)

// sdkApp is the installed Hearth app for host that may use perm ("" = any).
func (s *Server) sdkApp(host, perm string) (catalog.App, bool) {
	a, ok := s.Catalog.ForHost(strings.TrimPrefix(strings.ToLower(host), "www."))
	if !ok || len(a.SDK) == 0 || !slices.Contains(s.Settings.Get().Installed, a.ID) {
		return catalog.App{}, false
	}
	if perm != "" && !slices.Contains(a.SDK, perm) {
		return catalog.App{}, false
	}
	return a, true
}

func (s *Server) sdkCall(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Host     string
		Title    string
		Subtitle string
		URL      string
		Artwork  string
		Position float64
		Duration float64
		Start    float64
		Detail   string
		Page     string // the app page to come back to (Continue watching)
	}
	if !readJSON(w, r, &req) {
		return
	}
	call := r.PathValue("call")
	// The permission each call needs ("" = any Hearth app).
	perm, known := map[string]string{"hello": "", "profile": "profile", "continue": "continue", "play": "player", "toast": "notify", "home": ""}[call]
	if !known {
		jsonErr(w, http.StatusNotFound, "unknown call")
		return
	}
	app, allowed := s.sdkApp(req.Host, perm)
	if !allowed {
		jsonErr(w, http.StatusForbidden, "not a Hearth app with that permission")
		return
	}
	httpsOnly := func(u string) bool {
		p, err := url.Parse(u)
		return err == nil && (p.Scheme == "https" || p.Scheme == "http") && p.Host != ""
	}
	switch call {
	case "hello":
		writeJSON(w, map[string]any{"sdk": app.SDK, "app": app.Name, "version": s.Version})
	case "profile":
		p := s.Profiles.Current()
		writeJSON(w, map[string]string{"id": p.ID, "name": p.Name, "color": p.Color})
	case "continue":
		if req.Title == "" || (req.URL != "" && !httpsOnly(req.URL)) {
			jsonErr(w, http.StatusBadRequest, "title (and an http(s) url) needed")
			return
		}
		if st := s.Settings.Get(); st.HistoryEnabled && !slices.Contains(st.HistoryOff, app.ID) {
			s.Watch.Upsert(watch.Entry{ID: watch.Key(app.ID, req.Title), AppID: app.ID, Title: clip(req.Title, 120),
				Subtitle: clip(req.Subtitle, 120), URL: req.URL, Artwork: req.Artwork, Position: req.Position,
				Duration: req.Duration, Exact: true, Source: "web"})
			s.Bus.Publish("continue", nil)
		}
		ok(w)
	case "play":
		if !httpsOnly(req.URL) {
			jsonErr(w, http.StatusBadRequest, "an http(s) video URL is needed")
			return
		}
		title := clip(req.Title, 120)
		record := func(pos, dur float64) { // progress shows up in Continue watching
			if pos < 10 || req.Page == "" || !httpsOnly(req.Page) {
				return
			}
			if st := s.Settings.Get(); st.HistoryEnabled && !slices.Contains(st.HistoryOff, app.ID) {
				s.Watch.Upsert(watch.Entry{ID: watch.Key(app.ID, title), AppID: app.ID, Title: title,
					Subtitle: clip(req.Subtitle, 120), URL: req.Page, Artwork: req.Artwork, Position: pos, Duration: dur, Exact: true, Source: "web"})
			}
		}
		s.wakeTV()
		err := s.Player.Play(player.Request{URL: req.URL, Title: title, Start: req.Start, Artwork: req.Artwork,
			OnProgress: func(pos, dur float64, _ bool) { record(pos, dur) }, OnStop: record})
		if err != nil {
			jsonErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		ok(w)
	case "toast":
		s.notice(clip(req.Title, 80), clip(req.Detail, 160))
		ok(w)
	case "home":
		s.Action("home")
		ok(w)
	}
}
