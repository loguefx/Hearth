package api

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"hearth/internal/flatpak"
	"hearth/internal/profiles"
	"hearth/internal/speech"
	"hearth/internal/tmdb"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"hearth/internal/catalog"
	"hearth/internal/clock"
	"hearth/internal/config"
	"hearth/internal/input"
	"hearth/internal/media"
	"hearth/internal/network"
	"hearth/internal/player"
	"hearth/internal/sysinfo"
	"hearth/internal/watch"
)

// --- state & settings ------------------------------------------------------------

func publicSettings(st config.Settings) config.Settings {
	st.Jellyfin.Token = ""
	st.TMDBSet, st.TMDBKey = st.TMDBKey != "", ""
	return st
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	st := s.Settings.Get()
	browser, chromium := s.Launcher.BrowserInfo()
	writeJSON(w, map[string]any{
		"version":      s.Version,
		"dev":          s.Dev,
		"mode":         s.Launcher.Mode,
		"settings":     publicSettings(st),
		"jellyfin":     map[string]any{"connected": s.Jellyfin.Connected(), "server": st.Jellyfin.Server, "user": st.Jellyfin.UserName},
		"cec":          s.CEC.Status(),
		"browser":      map[string]any{"name": browser, "chromium": chromium},
		"mpv":          player.Available(),
		"voice":        speech.Available(),
		"remoteUrl":    s.remoteURL(),
		"profile":      s.currentProfile(),
		"parentPIN":    s.Profiles.HasPIN(),
		"profileCount": len(s.Profiles.List()),
		"running":      s.Launcher.Running(),
	})
}

func (s *Server) remoteURL() string {
	// A secure address through the homelab (https://tv.home.example.net): phones get the
	// microphone features (voice search, measuring sound delays) only on https pages.
	if a := strings.TrimRight(s.Settings.Get().RemoteAddress, "/"); a != "" {
		return a + "/remote"
	}
	info := sysinfo.Get()
	port := ""
	if s.Port != "80" {
		port = ":" + s.Port
	}
	if len(info.Addresses) > 0 {
		return "http://" + info.Addresses[0] + port + "/remote"
	}
	return "http://" + info.Hostname + ".local" + port + "/remote"
}

// viaHTTPS: the phone reached Hearth over https (through the homelab's proxy).
func viaHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// rateLimit allows n events per window (pairing: each start shows a new code on the TV,
// so unlimited starts would let someone guess codes).
type rateLimit struct {
	mu     sync.Mutex
	n      int
	window time.Duration
	times  []time.Time
}

func (l *rateLimit) allow() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.n == 0 {
		l.n, l.window = 12, 10*time.Minute // pairing: plenty for people, too few for guessing
	}
	now := time.Now()
	kept := l.times[:0]
	for _, t := range l.times {
		if now.Sub(t) < l.window {
			kept = append(kept, t)
		}
	}
	l.times = kept
	if len(l.times) >= l.n {
		return false
	}
	l.times = append(l.times, now)
	return true
}

func (s *Server) updateSettings(w http.ResponseWriter, r *http.Request) {
	var patch json.RawMessage
	if !readJSON(w, r, &patch) {
		return
	}
	before := s.Settings.Get()
	st, err := s.Settings.Update(func(st *config.Settings) error {
		jf := st.Jellyfin
		if err := json.Unmarshal(patch, st); err != nil {
			return err
		}
		st.Jellyfin = jf            // only changed through login/logout
		st.TMDBKey = before.TMDBKey // only changed through /api/search/key (checked first)
		st.Region = strings.ToUpper(strings.TrimSpace(st.Region))
		if len(st.Region) != 2 {
			st.Region = before.Region
		}
		st.HomeAssistant = before.HomeAssistant // only changed through /api/homeassistant (tested first)
		st.Display.Mode = before.Display.Mode   // the mode only changes through /api/display (with "keep this?")
		st.TVName = strings.TrimSpace(st.TVName)
		if st.TVName == "" {
			st.TVName = "Hearth"
		}
		if st.Theme != "light" {
			st.Theme = "dark"
		}
		if !slices.Contains([]string{"", "blue", "violet", "rose", "amber", "green", "teal"}, st.Accent) {
			st.Accent = ""
		}
		st.Screensaver = max(0, min(st.Screensaver, 60))
		st.Overscan = max(0, min(st.Overscan, 6))
		st.Standby.IdleHours = max(0, min(st.Standby.IdleHours, 24))
		st.Standby.DeepMins = max(0, min(st.Standby.DeepMins, 240))
		if !slices.Contains([]string{"ask", "allow", "block"}, st.Casting.Guests) {
			st.Casting.Guests = "ask"
		}
		if st.Updates.Channel != "beta" {
			st.Updates.Channel = "stable"
		}
		if f := strings.TrimSpace(st.Updates.Feed); f != "" && !strings.HasPrefix(f, "https://") && !strings.HasPrefix(f, "http://") {
			return fmt.Errorf("update feed must be an http(s) URL")
		}
		if st.MaxRunningApps < 1 || st.MaxRunningApps > 6 {
			st.MaxRunningApps = 2
		}
		st.RemoteAddress = strings.TrimSuffix(strings.TrimRight(strings.TrimSpace(st.RemoteAddress), "/"), "/remote")
		if a := st.RemoteAddress; a != "" {
			if u, err := url.Parse(a); err != nil || u.Scheme != "https" || u.Host == "" || u.Path != "" || u.RawQuery != "" {
				return fmt.Errorf("the secure address should look like https://tv.home.example.net")
			}
		}
		return nil
	})
	if err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if before.TVName != st.TVName || before.CEC != st.CEC {
		go s.ApplyCEC()
	}
	if !slices.Equal(before.Sources, st.Sources) {
		go func() {
			s.Catalog.Refresh(s.Ctx, st.Sources)
			s.Bus.Publish("catalog", nil)
		}()
	}
	if !st.HistoryEnabled && before.HistoryEnabled {
		s.Watch.Clear("")
	}
	s.Bus.Publish("settings", publicSettings(st))
	writeJSON(w, publicSettings(st))
}

// ApplyCEC (re)starts CEC according to settings.
func (s *Server) ApplyCEC() {
	st := s.Settings.Get()
	if !st.CEC.Enabled {
		s.CEC.Stop()
		return
	}
	s.CEC.Start(s.Ctx, st.CEC.Device, st.TVName)
	s.Bus.Publish("cec", s.CEC.Status())
}

// --- catalog & apps ----------------------------------------------------------------

type appView struct {
	catalog.App
	Installed   bool   `json:"installed"`
	Available   bool   `json:"available"`
	Downloading bool   `json:"downloading,omitempty"` // a Flathub app being installed
	Note        string `json:"note,omitempty"`
}

func (s *Server) view(a catalog.App, st config.Settings) appView {
	v := appView{App: a, Installed: slices.Contains(st.Installed, a.ID), Available: true}
	s.dlMu.Lock()
	v.Downloading = s.downloading[a.ID]
	s.dlMu.Unlock()
	switch {
	case !a.RunsHere():
		v.Available, v.Note = false, "Not available on this device"
	case a.Flatpak != "" && !flatpak.Available():
		v.Available, v.Note = false, "Needs the Hearth image (it installs from Flathub)"
	case len(a.Command) > 0 && a.Flatpak == "":
		if _, err := exec.LookPath(a.Command[0]); err != nil {
			v.Available, v.Note = false, a.Command[0]+" is not included in this build yet"
		}
	}
	return v
}

// installFlatpak downloads a Flathub app in the background; it joins Home when it's done.
func (s *Server) installFlatpak(a catalog.App) {
	s.dlMu.Lock()
	if s.downloading == nil {
		s.downloading = map[string]bool{}
	}
	if s.downloading[a.ID] {
		s.dlMu.Unlock()
		return
	}
	s.downloading[a.ID] = true
	s.dlMu.Unlock()
	s.Bus.Publish("apps", nil)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
		defer cancel()
		err := flatpak.Install(ctx, a.Flatpak)
		s.dlMu.Lock()
		delete(s.downloading, a.ID)
		s.dlMu.Unlock()
		if err != nil {
			s.Log.Warn("app download failed", "app", a.ID, "err", err)
			s.notice("Couldn't install "+a.Name, err.Error())
		} else {
			_, _ = s.Settings.Update(func(st *config.Settings) error {
				if !slices.Contains(st.Installed, a.ID) {
					st.Installed = append(st.Installed, a.ID)
				}
				return nil
			})
			s.notice(a.Name+" is ready", "It's on Home.")
		}
		s.Bus.Publish("apps", nil)
	}()
}

func (s *Server) catalogList(w http.ResponseWriter, r *http.Request) {
	st := s.Settings.Get()
	all := s.Catalog.All()
	apps := make([]appView, 0, len(all))
	for _, a := range all {
		apps = append(apps, s.view(a, st))
	}
	// Installed apps in the user's order, for the Home row.
	var installed []appView
	kid, isKid := s.kid()
	for _, id := range st.Installed {
		if isKid && !slices.Contains(kid.Apps, id) {
			continue // a kids profile sees only its own apps
		}
		if a, ok := s.Catalog.Get(id); ok && !slices.Contains(st.Hidden, id) {
			installed = append(installed, s.view(a, st))
		}
	}
	writeJSON(w, map[string]any{"apps": apps, "installed": installed, "sourceErrors": s.Catalog.Errors()})
}

func (s *Server) catalogRefresh(w http.ResponseWriter, r *http.Request) {
	s.Catalog.Refresh(r.Context(), s.Settings.Get().Sources)
	s.catalogList(w, r)
}

type idReq struct {
	ID string `json:"id"`
}

func (s *Server) appInstall(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !readJSON(w, r, &req) {
		return
	}
	app, found := s.Catalog.Get(req.ID)
	if !found {
		jsonErr(w, http.StatusNotFound, "unknown app")
		return
	}
	if app.Flatpak != "" && !s.Dev {
		if v := s.view(app, s.Settings.Get()); !v.Available {
			jsonErr(w, http.StatusConflict, v.Note)
			return
		}
		if !flatpak.Installed(r.Context(), app.Flatpak) { // download it first
			s.installFlatpak(app)
			writeJSON(w, map[string]string{"state": "downloading"})
			return
		}
	}
	_, _ = s.Settings.Update(func(st *config.Settings) error {
		if !slices.Contains(st.Installed, req.ID) {
			st.Installed = append(st.Installed, req.ID)
		}
		st.Hidden = slices.DeleteFunc(st.Hidden, func(x string) bool { return x == req.ID })
		return nil
	})
	s.Bus.Publish("apps", nil)
	ok(w)
}

func (s *Server) appUninstall(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !readJSON(w, r, &req) {
		return
	}
	_, _ = s.Settings.Update(func(st *config.Settings) error {
		st.Installed = slices.DeleteFunc(st.Installed, func(x string) bool { return x == req.ID })
		return nil
	})
	s.Launcher.Close(req.ID)
	if a, found := s.Catalog.Get(req.ID); found && a.Flatpak != "" && !s.Dev {
		go func() { // free the space it took
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			_ = flatpak.Uninstall(ctx, a.Flatpak)
		}()
	}
	s.Bus.Publish("apps", nil)
	ok(w)
}

func (s *Server) appOrder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	_, _ = s.Settings.Update(func(st *config.Settings) error {
		var next []string
		for _, id := range req.IDs {
			if slices.Contains(st.Installed, id) && !slices.Contains(next, id) {
				next = append(next, id)
			}
		}
		for _, id := range st.Installed { // keep anything the client didn't mention
			if !slices.Contains(next, id) {
				next = append(next, id)
			}
		}
		st.Installed = next
		return nil
	})
	s.Bus.Publish("apps", nil)
	ok(w)
}

// resolveApp turns built-in apps into something launchable.
func (s *Server) resolveApp(id string) (catalog.App, error) {
	a, found := s.Catalog.Get(id)
	if !found {
		return a, fmt.Errorf("unknown app")
	}
	if id == "jellyfin" {
		st := s.Settings.Get()
		if !s.Jellyfin.Connected() {
			return a, fmt.Errorf("needs-login")
		}
		a.Kind, a.URL, a.Hosts = "web", st.Jellyfin.Server+"/web/", []string{hostOf(st.Jellyfin.Server)}
	}
	if a.Builtin && a.URL == "" {
		return a, fmt.Errorf("built-in view")
	}
	if err := s.appAllowed(id, a.Name); err != nil {
		return a, err
	}
	return a, nil
}

func (s *Server) appOpen(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	a, err := s.resolveApp(req.ID)
	if err != nil {
		jsonErr(w, http.StatusConflict, err.Error())
		return
	}
	if req.URL != "" && !sameService(a, req.URL) {
		jsonErr(w, http.StatusBadRequest, "link does not belong to "+a.Name)
		return
	}
	if err := s.Launcher.Open(a, req.URL); err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.wakeTV()
	ok(w)
}

// appSignOut forgets a service's sign-in on this TV, like "Clear data" on a Fire TV.
func (s *Server) appSignOut(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.ID == "jellyfin" {
		s.jfLogout(w, r)
		return
	}
	a, found := s.Catalog.Get(req.ID)
	if !found || a.Kind == "native" {
		jsonErr(w, http.StatusBadRequest, "nothing to sign out of")
		return
	}
	if err := s.Launcher.SignOut(a.ID); err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w)
}

// sameService guards the rule "a tile always opens the service you watched it on".
func sameService(a catalog.App, link string) bool {
	h := hostOf(link)
	if h == hostOf(a.URL) {
		return true
	}
	for _, x := range a.Hosts {
		if h == x || strings.HasSuffix(h, "."+x) {
			return true
		}
	}
	return false
}

func hostOf(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return strings.ToLower(p.Hostname())
}

func (s *Server) wakeTV() {
	if s.Standby() { // something is about to play: come out of standby (this turns the TV on)
		s.Wake("playback", false)
		return
	}
	st := s.Settings.Get()
	if st.CEC.Enabled && st.CEC.PowerOnTV {
		go func() { _ = s.CEC.WakeTV(st.CEC.SwitchInput) }()
	}
}

// --- continue watching ------------------------------------------------------------

type tile struct {
	watch.Entry
	AppName string `json:"appName"`
	Color   string `json:"color"`
	Ink     string `json:"ink"`
}

func (s *Server) jellyfinResume(ctx context.Context) []watch.Entry {
	if !s.Jellyfin.Connected() {
		return nil
	}
	s.jfMu.Lock()
	defer s.jfMu.Unlock()
	if time.Since(s.jfAt) < 20*time.Second {
		return s.jfCache
	}
	items, err := s.Jellyfin.Resume(ctx)
	if err != nil {
		s.Log.Warn("jellyfin resume", "err", err)
		return s.jfCache
	}
	var out []watch.Entry
	for _, it := range items {
		e := watch.Entry{
			ID: "jf-" + it.ID, AppID: "jellyfin", Title: it.Name, Position: it.Position(), Duration: it.Duration(),
			Exact: true, Source: "jellyfin", ItemID: it.ID, UpdatedAt: it.UserData.LastPlayedDate,
		}
		if it.SeriesName != "" {
			e.Title = it.SeriesName
			e.Subtitle = fmt.Sprintf("S%d · E%d · %s", it.SeasonNumber, it.EpisodeNumber, it.Name)
		} else if it.ProductionYear > 0 {
			e.Subtitle = fmt.Sprint(it.ProductionYear)
		}
		if id, typ, tag := it.Backdrop(); id != "" {
			e.Artwork = "/api/jellyfin/image?" + url.Values{"id": {id}, "type": {typ}, "tag": {tag}}.Encode()
		}
		out = append(out, e)
	}
	s.jfCache, s.jfAt = out, time.Now()
	return out
}

func (s *Server) continueList(w http.ResponseWriter, r *http.Request) {
	st := s.Settings.Get()
	entries := s.jellyfinResume(r.Context())
	if st.HistoryEnabled {
		for _, e := range s.Watch.List() {
			if !slices.Contains(st.HistoryOff, e.AppID) {
				entries = append(entries, e)
			}
		}
	}
	slices.SortStableFunc(entries, func(a, b watch.Entry) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	out := make([]tile, 0, len(entries))
	for _, e := range entries {
		t := tile{Entry: e}
		if a, ok := s.Catalog.Get(e.AppID); ok {
			t.AppName, t.Color, t.Ink = a.Name, a.Color, a.Ink
		}
		out = append(out, t)
	}
	writeJSON(w, out)
}

func (s *Server) findEntry(id string) (watch.Entry, bool) {
	if e, ok := s.Watch.Get(id); ok {
		return e, true
	}
	for _, e := range s.jellyfinResume(context.Background()) {
		if e.ID == id {
			return e, true
		}
	}
	return watch.Entry{}, false
}

func (s *Server) continueOpen(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID   string `json:"id"`
		Mode string `json:"mode"` // resume | restart | show
	}
	if !readJSON(w, r, &req) {
		return
	}
	e, found := s.findEntry(req.ID)
	if !found {
		jsonErr(w, http.StatusNotFound, "no longer in Continue watching")
		return
	}
	var err error
	switch e.Source {
	case "jellyfin":
		if req.Mode == "show" {
			err = s.openApp("jellyfin", "")
		} else {
			err = s.playJellyfin(e.ItemID, req.Mode == "restart")
		}
	case "local":
		start := e.Position
		if req.Mode == "restart" {
			start = 0
		}
		err = s.playLocal(e.URL, start)
	default:
		link := e.URL
		if req.Mode == "show" || !e.Exact {
			link = e.ShowURL // empty = the app's own home page
		}
		err = s.openApp(e.AppID, link)
	}
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w)
}

func (s *Server) openApp(id, link string) error {
	a, err := s.resolveApp(id)
	if err != nil {
		return err
	}
	if link != "" && !sameService(a, link) {
		link = ""
	}
	s.wakeTV()
	return s.Launcher.Open(a, link)
}

func (s *Server) continueRemove(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !readJSON(w, r, &req) {
		return
	}
	if strings.HasPrefix(req.ID, "jf-") {
		jsonErr(w, http.StatusBadRequest, "remove Jellyfin items from Jellyfin (mark as watched)")
		return
	}
	s.Watch.Remove(req.ID)
	s.Bus.Publish("continue", nil)
	ok(w)
}

// watchReport receives progress from the Companion extension running inside web apps.
// resumeAt: where this profile stopped in the video at url (a website's), for the
// companion to continue there when the site itself starts from the beginning. 0 = start.
func (s *Server) resumeAt(appID, url string) float64 {
	if url == "" {
		return 0
	}
	for _, e := range s.Watch.List() {
		if e.AppID == appID && e.URL == url && e.Exact && !e.Live && !e.Finished() && e.Position > 30 {
			return e.Position
		}
	}
	return 0
}

func (s *Server) watchReport(w http.ResponseWriter, r *http.Request) {
	var rep struct {
		Host, Title, Subtitle, URL, ShowURL, Artwork, Key string
		Position, Duration                                float64
		Live, Exact                                       bool
	}
	if !readJSON(w, r, &rep) {
		return
	}
	st := s.Settings.Get()
	a, found := s.Catalog.ForHost(rep.Host)
	if !found && st.Jellyfin.Server != "" && rep.Host == hostOf(st.Jellyfin.Server) {
		ok(w) // Jellyfin tracks its own progress
		return
	}
	if !found || !st.HistoryEnabled || slices.Contains(st.HistoryOff, a.ID) || rep.Title == "" {
		ok(w)
		return
	}
	if !sameService(a, rep.URL) {
		jsonErr(w, http.StatusBadRequest, "url/app mismatch")
		return
	}
	if rep.ShowURL != "" && !sameService(a, rep.ShowURL) {
		rep.ShowURL = ""
	}
	if rep.Artwork != "" && !strings.HasPrefix(rep.Artwork, "https://") {
		rep.Artwork = ""
	}
	key := rep.Title
	if rep.Key != "" {
		key = rep.Key
	}
	s.Watch.Upsert(watch.Entry{
		ID: watch.Key(a.ID, key), AppID: a.ID, Title: clip(rep.Title, 120), Subtitle: clip(rep.Subtitle, 160),
		URL: rep.URL, ShowURL: rep.ShowURL, Artwork: rep.Artwork, Position: rep.Position, Duration: rep.Duration,
		Live: rep.Live || a.Live, Exact: rep.Exact, Source: "web",
	})
	s.Bus.Publish("continue", nil)
	ok(w)
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func (s *Server) watchClear(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AppID string `json:"appId"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	s.Watch.Clear(req.AppID)
	s.Bus.Publish("continue", nil)
	ok(w)
}

// --- playback ---------------------------------------------------------------------

func (s *Server) playJellyfin(id string, restart bool) error {
	if restart {
		return s.playJellyfinAt(id, 0, true)
	}
	return s.playJellyfinAt(id, 0, false)
}

// playJellyfinAt plays from start seconds, or from the saved position when !hasStart.
func (s *Server) playJellyfinAt(id string, startAt float64, hasStart bool) error {
	ctx := context.Background()
	it, err := s.Jellyfin.Playable(ctx, id)
	if err != nil {
		return err
	}
	if err := s.appAllowed("jellyfin", "Jellyfin"); err != nil {
		return err
	}
	if err := s.ratingAllowed(it.OfficialRating); err != nil {
		return err
	}
	start := it.Position()
	if hasStart {
		start = startAt
	}
	title := it.Name
	if it.SeriesName != "" {
		title = fmt.Sprintf("%s · S%d E%d · %s", it.SeriesName, it.SeasonNumber, it.EpisodeNumber, it.Name)
	}
	_ = s.Jellyfin.Report(ctx, "start", it.ID, start, false)
	// Skip intro / up next: markers and the following episode (quick lookups; playback
	// starts without them if the server is slow).
	mctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	m := s.Jellyfin.Markers(mctx, it.ID, it.Duration())
	nextEp, hasNext := s.Jellyfin.NextEpisode(mctx, it)
	cancel()
	extras := &player.Extras{Credits: m.Credits, Info: s.pauseInfo(it), Move: len(s.Peers.List()) > 0}
	for _, k := range m.Skips {
		extras.Skips = append(extras.Skips, player.Skip{Start: k.Start, End: k.End, Label: k.Label})
	}
	var onNext func()
	// Watching together: the group decides when to pause, play and seek; no autoplay.
	s.tg.mu.Lock()
	group := s.tg.active && s.tg.item == it.ID
	loading := group && s.tg.loading
	s.tg.mu.Unlock()
	var onMessage func([]string)
	if group {
		extras.Together, hasNext, onMessage = true, false, s.togetherAsk
	}
	if hasNext {
		extras.Next = &player.Next{Title: nextEp.Name, Subtitle: fmt.Sprintf("S%d E%d", nextEp.SeasonNumber, nextEp.EpisodeNumber)}
		onNext = func() {
			if s.sleepWantsStop() { // the sleep timer says: this was the last one
				return
			}
			if err := s.playJellyfinAt(nextEp.ID, 0, false); err != nil {
				s.notice("Couldn't play the next episode", err.Error())
			}
		}
	}
	s.wakeTV()
	if !group {
		s.partyNote(&partySource{Kind: "jellyfin", ID: it.ID, Title: title, Artwork: func() string { c := toCard(it); return cmp.Or(c.Wide, c.Backdrop, c.Poster) }()})
	}
	s.peer.mu.Lock()
	s.peer.jfPlaying = it.ID // so it can be moved to another TV
	s.peer.mu.Unlock()
	return s.Player.Play(player.Request{
		URL: s.Jellyfin.StreamURL(it.ID), Title: title, Start: start, Extras: extras, OnNext: onNext,
		Paused: loading, OnMessage: onMessage,
		OnMove: func(pos float64) {
			// Remember it for a couple of minutes while the TV asks where to.
			s.peer.mu.Lock()
			s.peer.pending, s.peer.pendingAt = &movable{Kind: "jellyfin", ID: it.ID, Position: pos, Title: title, Profile: s.Profiles.Current().ID}, time.Now()
			s.peer.mu.Unlock()
			s.Bus.Publish("move-ask", title)
		},
		Artwork:    func() string { c := toCard(it); return cmp.Or(c.Wide, c.Backdrop, c.Poster) }(),
		OnProgress: func(pos, dur float64, paused bool) { _ = s.Jellyfin.Report(ctx, "progress", it.ID, pos, paused) },
		OnStop: func(pos, dur float64) {
			if group { // stopped here: leave the watch party (the others carry on)
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					s.tg.mu.Lock()
					still := s.tg.active && s.tg.item == it.ID
					s.tg.mu.Unlock()
					if still && !s.Player.Playing() {
						_ = s.Jellyfin.SyncLeave(ctx)
						s.leftGroup()
					}
				}()
			}
			s.peer.mu.Lock()
			if s.peer.jfPlaying == it.ID {
				s.peer.jfPlaying = ""
			}
			s.peer.mu.Unlock()
			_ = s.Jellyfin.Report(ctx, "stop", it.ID, pos, false)
			s.jfMu.Lock()
			s.jfAt = time.Time{}
			s.jfMu.Unlock()
			s.Bus.Publish("continue", nil)
		},
	})
}

func (s *Server) playLocal(path string, start float64) error {
	roots := s.mediaRoots()
	if !media.Allowed(roots, path) || !media.IsVideo(path) {
		return fmt.Errorf("not a playable media file")
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	id := watch.Key("local-files", path)
	record := func(pos, dur float64) {
		st := s.Settings.Get()
		if !st.HistoryEnabled || slices.Contains(st.HistoryOff, "local-files") || pos < 10 {
			return
		}
		s.Watch.Upsert(watch.Entry{ID: id, AppID: "local-files", Title: name, Subtitle: filepath.Base(filepath.Dir(path)),
			URL: path, Position: pos, Duration: dur, Exact: true, Source: "local"})
	}
	s.wakeTV()
	s.partyNote(&partySource{Kind: "local", ID: path, Title: name})
	return s.Player.Play(player.Request{
		URL: path, Title: name, Start: start,
		OnProgress: func(pos, dur float64, _ bool) { record(pos, dur) },
		OnStop:     func(pos, dur float64) { record(pos, dur); s.Bus.Publish("continue", nil) },
	})
}

// --- jellyfin ---------------------------------------------------------------------

func (s *Server) jfLogin(w http.ResponseWriter, r *http.Request) {
	var req struct{ Server, Username, Password string }
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.Jellyfin.Login(r.Context(), req.Server, req.Username, req.Password); err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_, _ = s.Settings.Update(func(st *config.Settings) error {
		if !slices.Contains(st.Installed, "jellyfin") {
			st.Installed = append([]string{"jellyfin"}, st.Installed...)
		}
		return nil
	})
	s.Bus.Publish("continue", nil)
	s.Bus.Publish("apps", nil)
	s.Bus.Publish("state", nil) // the TV screen re-reads Jellyfin's status
	s.state(w, r)
}

func (s *Server) jfLogout(w http.ResponseWriter, r *http.Request) {
	_ = s.Jellyfin.Logout()
	s.jfMu.Lock()
	s.jfCache, s.jfAt = nil, time.Time{}
	s.jfMu.Unlock()
	s.Bus.Publish("continue", nil)
	s.Bus.Publish("state", nil)
	s.state(w, r)
}

func (s *Server) jfPlay(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID      string `json:"id"`
		Restart bool   `json:"restart"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.playJellyfin(req.ID, req.Restart); err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w)
}

var safeID = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

func (s *Server) jfImage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id, typ := q.Get("id"), q.Get("type")
	if !safeID.MatchString(id) || !slices.Contains([]string{"Backdrop", "Thumb", "Primary", "Logo"}, typ) {
		http.NotFound(w, r)
		return
	}
	width, _ := strconv.Atoi(q.Get("w"))
	s.Jellyfin.ProxyImage(w, r, id, typ, q.Get("tag"), width)
}

// --- search -----------------------------------------------------------------------

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	type result struct {
		Kind     string          `json:"kind"` // app | jellyfin | title (TMDB)
		ID       string          `json:"id"`
		Title    string          `json:"title"`
		Subtitle string          `json:"subtitle"`
		Artwork  string          `json:"artwork,omitempty"`
		Color    string          `json:"color,omitempty"`
		Ink      string          `json:"ink,omitempty"`
		Services []tmdb.Provider `json:"services,omitempty"`
	}
	out := []result{}
	if q == "" {
		writeJSON(w, out)
		return
	}
	lq := strings.ToLower(q)
	for _, a := range s.Catalog.All() {
		if strings.Contains(strings.ToLower(a.Name), lq) {
			out = append(out, result{Kind: "app", ID: a.ID, Title: a.Name, Subtitle: "App", Color: a.Color, Ink: a.Ink})
		}
	}
	// Films and shows in the Jellyfin library, by name and year: a TMDB result for the same
	// title offers "Your library" first instead of being listed twice.
	type libItem struct {
		id   string
		year int
	}
	library := map[string][]libItem{}
	libIndex := map[string]int{} // jellyfin id → position in out
	if s.Jellyfin.Connected() {
		items, err := s.Jellyfin.Search(r.Context(), q)
		if err == nil {
			for _, it := range items {
				if it.Type == "Movie" || it.Type == "Series" {
					k := normTitle(it.Name)
					library[k] = append(library[k], libItem{it.ID, it.ProductionYear})
					libIndex[it.ID] = len(out)
				}
				res := result{Kind: "jellyfin", ID: it.ID, Title: it.Name, Subtitle: it.Type + " · Jellyfin"}
				if it.Type == "Episode" {
					res.Subtitle = fmt.Sprintf("%s · S%d E%d · Jellyfin", it.SeriesName, it.SeasonNumber, it.EpisodeNumber)
				}
				if it.ImageTags["Primary"] != "" {
					res.Artwork = "/api/jellyfin/image?" + url.Values{"id": {it.ID}, "type": {"Primary"}, "tag": {it.ImageTags["Primary"]}}.Encode()
				}
				out = append(out, res)
			}
		}
	}
	// Films and shows on any service (TMDB), when a key is set.
	if st := s.Settings.Get(); st.TMDBKey != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		titles, err := s.TMDB.Search(ctx, st.TMDBKey, q, st.Region, st.Language)
		cancel()
		merged := map[int]bool{}
		for _, t := range titles {
			// Your library first, then services you have the app for, then the rest.
			t.Services = orderServices(t.Services, st.Installed)
			for _, li := range library[normTitle(t.Name)] {
				if y, _ := strconv.Atoi(t.Year); li.year == 0 || y == 0 || abs(li.year-y) <= 1 {
					t.Services = append([]tmdb.Provider{{AppID: "jellyfin", Name: "Your library", ItemID: li.id}}, t.Services...)
					merged[libIndex[li.id]] = true
					break
				}
			}
			sub := t.Year
			if t.Type == "tv" {
				sub = strings.TrimSpace(sub + " · Series")
			}
			svc := t.Services
			if len(svc) > 0 && svc[0].ItemID != "" {
				sub += " · In your library"
				svc = svc[1:]
			}
			if len(svc) > 0 {
				names := []string{}
				for _, p := range svc[:min(3, len(svc))] {
					names = append(names, p.Name)
				}
				sub += map[bool]string{true: " · Also on ", false: " · On "}[len(svc) < len(t.Services)] + strings.Join(names, ", ")
			} else if len(t.Services) == 0 {
				sub += " · Not on a streaming service here"
			}
			out = append(out, result{Kind: "title", ID: fmt.Sprintf("tmdb-%s-%d", t.Type, t.ID), Title: t.Name,
				Subtitle: strings.TrimPrefix(sub, " · "), Artwork: t.Poster, Services: t.Services})
		}
		if len(merged) > 0 { // the library entries now inside a TMDB result
			kept := out[:0]
			for i, res := range out {
				if !merged[i] {
					kept = append(kept, res)
				}
			}
			out = kept
		}
		if err != nil {
			s.Log.Warn("TMDB search", "err", err)
		}
	}
	writeJSON(w, out)
}

// searchKey saves the TMDB key after checking it works.
func (s *Server) searchKey(w http.ResponseWriter, r *http.Request) {
	var req struct{ Key string }
	if !readJSON(w, r, &req) {
		return
	}
	key := strings.TrimSpace(req.Key)
	if key != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		if _, err := s.TMDB.Search(ctx, key, "the", "US", "en-US"); err != nil {
			jsonErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	st, err := s.Settings.Update(func(st *config.Settings) error { st.TMDBKey = key; return nil })
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.Bus.Publish("settings", publicSettings(st))
	ok(w)
}

// searchOpen opens a service's own search for a title (from a TMDB result).
func (s *Server) searchOpen(w http.ResponseWriter, r *http.Request) {
	var req struct{ AppID, Title string }
	if !readJSON(w, r, &req) {
		return
	}
	u := tmdb.SearchURL(req.AppID, clip(req.Title, 200))
	if u == "" {
		jsonErr(w, http.StatusBadRequest, "can't search that app")
		return
	}
	if err := s.openApp(req.AppID, u); err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w)
}

// --- local files ------------------------------------------------------------------

func (s *Server) files(w http.ResponseWriter, r *http.Request) {
	roots := s.mediaRoots()
	p := r.URL.Query().Get("path")
	if p == "" {
		writeJSON(w, map[string]any{"path": "", "entries": roots})
		return
	}
	list, err := media.List(roots, p)
	if err != nil {
		jsonErr(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, map[string]any{"path": p, "entries": list})
}

func (s *Server) filePlay(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.appAllowed("local-files", "Local Files"); err != nil {
		jsonErr(w, http.StatusForbidden, err.Error())
		return
	}
	start := 0.0
	if e, ok := s.Watch.Get(watch.Key("local-files", req.Path)); ok {
		start = e.Position
	}
	if err := s.playLocal(req.Path, start); err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ok(w)
}

// --- input, casting, home ---------------------------------------------------------

// Action handles a remote button from any source (CEC, phone remote).
func (s *Server) Action(a string) {
	s.Active()
	if s.Standby() { // the press that wakes Hearth only wakes it
		s.Wake("remote", false)
		return
	}
	st := s.Settings.Get()
	switch a {
	case "home":
		_ = s.Launcher.Home()
		s.Bus.Publish("home", nil)
		return
	case "power": // a remote's power button: rest (the next press wakes)
		s.EnterStandby("remote")
		return
	case "search":
		_ = s.Launcher.Home()
		s.Bus.Publish("search", nil)
		return
	case "menu":
		// During native playback the menu button opens the player's own menu
		// (subtitles, audio, speed), like the settings button on a Chromecast remote.
		// (Sway owns the Menu key, so this goes to mpv directly.)
		if s.Player != nil && s.Player.Playing() && s.Player.Command("script-message", "hearth", "menu") == nil {
			return
		}
		if m, ok := s.current(); ok && m.Kind == "app" {
			s.peer.mu.Lock()
			s.peer.pending, s.peer.pendingAt = m, time.Now()
			s.peer.mu.Unlock()
		}
		_ = s.Launcher.Home()
		s.Bus.Publish("quickpanel", nil)
		return
	case "replay": // "What did they say?": back 10 s with subtitles on
		if s.Player != nil && s.Player.Playing() {
			_ = s.Player.Command("script-message", "hearth", "replay")
		}
		return
	case "volup", "voldown", "mute":
		if st.CEC.Enabled && st.CEC.VolumeViaTV && s.CEC.Status().Available {
			if err := s.CEC.Volume(a); err == nil {
				return
			}
		}
	}
	if s.Keyboard != nil {
		if code, ok := input.Injected[a]; ok {
			_ = s.Keyboard.Tap(code)
		}
		return
	}
	s.Bus.Publish("key", a) // dev mode: the shell handles it directly
}

func (s *Server) inputKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key string `json:"key"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if _, known := input.Injected[req.Key]; !known && !slices.Contains([]string{"home", "menu", "power", "search", "replay"}, req.Key) {
		jsonErr(w, http.StatusBadRequest, "unknown key")
		return
	}
	s.Action(req.Key)
	ok(w)
}

func (s *Server) inputText(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	req.Text = clip(req.Text, 500)
	// The shell fills its focused field itself; when a web app is in front, type into it.
	if s.Keyboard != nil && s.Launcher.Foreground() != "shell" && s.Launcher.Foreground() != "" {
		_ = s.Keyboard.Type(req.Text)
	} else {
		s.Bus.Publish("text", req.Text)
	}
	ok(w)
}

var (
	ytID     = regexp.MustCompile(`(?:youtube\.com/(?:watch\?(?:.*&)?v=|shorts/|live/|embed/)|youtu\.be/)([A-Za-z0-9_-]{11})`)
	mediaExt = regexp.MustCompile(`(?i)\.(mp4|mkv|webm|mov|m4v|m3u8|mpd|mp3|flac|ogg|ts)(\?|$)`)
)

func (s *Server) cast(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL  string `json:"url"`
		From string `json:"from"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	u, err := url.Parse(strings.TrimSpace(req.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		jsonErr(w, http.StatusBadRequest, "that doesn't look like a web link")
		return
	}
	link := u.String()
	from := clip(req.From, 40)
	if from == "" {
		from = "A phone"
	}
	switch {
	case ytID.MatchString(link):
		id := ytID.FindStringSubmatch(link)[1]
		err = s.openApp("youtube", "https://www.youtube.com/tv#/watch?v="+id)
		s.Bus.Publish("cast", map[string]string{"from": from, "title": "YouTube video", "via": "Link"})
	case mediaExt.MatchString(u.Path):
		s.wakeTV()
		err = s.Player.Play(player.Request{URL: link, Title: filepath.Base(u.Path)})
		s.Bus.Publish("cast", map[string]string{"from": from, "title": filepath.Base(u.Path), "via": "Link"})
	default:
		if a, found := s.Catalog.ForHost(u.Hostname()); found {
			err = s.openApp(a.ID, link)
		} else {
			s.wakeTV()
			err = s.Launcher.Open(catalog.App{ID: "web", Name: "Web", Kind: "web", URL: link}, link)
		}
		s.Bus.Publish("cast", map[string]string{"from": from, "title": u.Hostname(), "via": "Link"})
	}
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w)
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	s.Action("home")
	ok(w)
}

// --- pairing ----------------------------------------------------------------------

func (s *Server) hello(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"tvName": s.Settings.Get().TVName, "paired": s.authorized(r), "theme": s.Settings.Get().Theme})
}

func (s *Server) pairStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if s.Bus.Subscribers() == 0 {
		jsonErr(w, http.StatusServiceUnavailable, "the TV screen isn't running")
		return
	}
	if !s.pairLimit.allow() {
		jsonErr(w, http.StatusTooManyRequests, "too many tries: wait a few minutes")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "Phone"
	}
	id, code := s.Pairs.Start(name)
	s.Bus.Publish("pair", map[string]string{"name": name, "code": code})
	writeJSON(w, map[string]string{"id": id})
}

func (s *Server) pairFinish(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID, Code string
		TZ       string `json:"tz"` // the phone's time zone
	}
	if !readJSON(w, r, &req) {
		return
	}
	token, err := s.Pairs.Finish(req.ID, req.Code)
	if err != nil {
		jsonErr(w, http.StatusForbidden, err.Error())
		return
	}
	// A TV that's still on UTC takes the first paired phone's time zone, so the clock is
	// right without asking (and without looking the location up online).
	if !s.Dev && req.TZ != "" && clock.Unset() && clock.Valid(req.TZ) {
		if err := clock.Set(req.TZ); err == nil {
			s.Bus.Publish("timezone", req.TZ)
		}
	}
	http.SetCookie(w, &http.Cookie{Name: "sb_token", Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: 400 * 24 * 3600, Secure: viaHTTPS(r)})
	s.Bus.Publish("paired", nil)
	ok(w)
}

func (s *Server) devices(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.Pairs.List()) }

func (s *Server) deviceRemove(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !readJSON(w, r, &req) {
		return
	}
	s.Pairs.Remove(req.ID)
	ok(w)
}

// --- CEC & system -----------------------------------------------------------------

func (s *Server) cecStatus(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.CEC.Status()) }

func (s *Server) cecAction(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"` // wake | standby | rescan
	}
	if !readJSON(w, r, &req) {
		return
	}
	var err error
	switch req.Action {
	case "wake":
		err = s.CEC.WakeTV(true)
	case "standby":
		err = s.CEC.StandbyTV()
	case "rescan":
		s.ApplyCEC()
	default:
		err = fmt.Errorf("unknown action")
	}
	if err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, s.CEC.Status())
}

func (s *Server) system(w http.ResponseWriter, r *http.Request) { writeJSON(w, sysinfo.Get()) }

// systemSlots: safe system updates (two system slots, /usr/lib/hearth/slot on the device).
func (s *Server) systemSlots(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"ab": false}
	if b, err := os.ReadFile("/data/system/status.json"); err == nil {
		_ = json.Unmarshal(b, &out)
	} else if _, err := os.Stat("/data/system/ab"); err == nil {
		out["ab"] = true
	}
	if cmd, err := os.ReadFile("/proc/cmdline"); err == nil {
		if m := regexp.MustCompile(`hearth\.slot=([ab])`).FindSubmatch(cmd); m != nil {
			out["current"] = string(m[1])
		}
	}
	for _, f := range []string{"updated", "rolled-back"} {
		if b, err := os.ReadFile("/data/system/" + f); err == nil {
			out[f] = strings.TrimSpace(string(b))
		}
	}
	writeJSON(w, out)
}

func (s *Server) timezone(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"zone": clock.Zone(), "zones": clock.Zones(), "canChange": !s.Dev})
}

func (s *Server) setTimezone(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Zone string `json:"zone"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if s.Dev {
		jsonErr(w, http.StatusConflict, "the time zone follows your PC in dev mode")
		return
	}
	if err := clock.Set(req.Zone); err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Bus.Publish("timezone", req.Zone)
	ok(w)
}

func (s *Server) power(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"` // reboot | poweroff
	}
	if !readJSON(w, r, &req) {
		return
	}
	if s.Dev {
		jsonErr(w, http.StatusConflict, "power controls are disabled in dev mode")
		return
	}
	if req.Action != "reboot" && req.Action != "poweroff" {
		jsonErr(w, http.StatusBadRequest, "unknown action")
		return
	}
	st := s.Settings.Get()
	if req.Action == "poweroff" && st.CEC.Enabled && st.CEC.StandbyTVOnPowerOff {
		_ = s.CEC.StandbyTV()
	}
	ok(w)
	go func() {
		time.Sleep(500 * time.Millisecond)
		_ = exec.Command("systemctl", req.Action).Run()
	}()
}

// --- updates ----------------------------------------------------------------------

func (s *Server) updateStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.Updater.Status())
}

func (s *Server) updateCheck(w http.ResponseWriter, r *http.Request) {
	st, err := s.Updater.Check(r.Context())
	if err != nil {
		jsonErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, st)
}

func (s *Server) updateInstall(w http.ResponseWriter, r *http.Request) {
	go func() {
		if err := s.Updater.Install(s.Ctx); err != nil {
			s.toast("Update failed", err.Error())
		}
	}()
	writeJSON(w, s.Updater.Status())
}

// --- wi-fi ------------------------------------------------------------------------

func (s *Server) wifiList(w http.ResponseWriter, r *http.Request) {
	st := network.GetStatus(r.Context())
	resp := map[string]any{"status": st, "networks": []network.Network{}}
	if s.hotspotOn() { // the radio is the setup hotspot now: offer what it saw before
		resp["networks"] = network.LastScan()
	} else if st.Available && r.URL.Query().Get("scan") != "0" {
		if list, err := network.Scan(r.Context()); err == nil {
			resp["networks"] = list
		} else {
			resp["error"] = err.Error()
		}
	}
	writeJSON(w, resp)
}

func (s *Server) wifiConnect(w http.ResponseWriter, r *http.Request) {
	var req struct{ SSID, Password string }
	if !readJSON(w, r, &req) {
		return
	}
	// The radio can't be both: during phone setup the hotspot goes off (the phone on it
	// reconnects at home) and comes back if joining fails, e.g. a wrong password.
	wasHotspot := s.hotspotOn()
	s.setup.mu.Lock()
	s.setup.joining = true
	s.setup.mu.Unlock()
	defer func() {
		s.setup.mu.Lock()
		s.setup.joining = false
		s.setup.mu.Unlock()
	}()
	s.stopHotspot(r)
	if err := network.Connect(r.Context(), req.SSID, req.Password); err != nil {
		if wasHotspot && !s.Settings.Get().SetupDone {
			_ = s.startHotspot(r)
			s.notice("Couldn't join "+req.SSID, "Check the password and try again from your phone.")
		}
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, network.GetStatus(r.Context()))
}

// --- phone remote: QR pairing, now playing ------------------------------------------

// pairInvite makes a QR-code link that pairs a phone on scan (shown on the TV).
func (s *Server) pairInvite(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]string{"url": s.remoteURL() + "#pair=" + s.Pairs.Invite()})
}

// pairAccept: a phone that scanned the TV's QR code.
func (s *Server) pairAccept(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Invite, Name string
		TZ           string `json:"tz"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "Phone"
	}
	token, err := s.Pairs.Accept(req.Invite, name)
	if err != nil {
		jsonErr(w, http.StatusForbidden, err.Error())
		return
	}
	if !s.Dev && req.TZ != "" && clock.Unset() && clock.Valid(req.TZ) {
		if err := clock.Set(req.TZ); err == nil {
			s.Bus.Publish("timezone", req.TZ)
		}
	}
	http.SetCookie(w, &http.Cookie{Name: "sb_token", Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: 400 * 24 * 3600, Secure: viaHTTPS(r)})
	s.Bus.Publish("paired", nil)
	if s.Settings.Get().SetupDone {
		s.notice(name+" paired", "It can now control this TV.")
	} else {
		s.Bus.Publish("setup-phone", name) // the TV's setup screen follows along
	}
	ok(w)
}

// nowPlaying for the phone remote: the player, or the web app on screen (from its last
// progress report).
func (s *Server) nowPlaying(w http.ResponseWriter, r *http.Request) {
	type np struct {
		player.NowPlaying
		Subtitle string `json:"subtitle,omitempty"`
		App      string `json:"app,omitempty"`
		Seekable bool   `json:"seekable"`
	}
	if n, ok := s.Player.Now(); ok {
		out := np{NowPlaying: n, Seekable: n.Duration > 0}
		if parts := strings.SplitN(n.Title, " · ", 2); len(parts) == 2 {
			out.Title, out.Subtitle = parts[0], parts[1]
		}
		writeJSON(w, out)
		return
	}
	if sp := s.spotifyNow(); sp.Active && sp.Title != "" {
		writeJSON(w, np{NowPlaying: player.NowPlaying{Title: sp.Title, Artwork: sp.Cover, Position: sp.Position, Duration: sp.Duration, Paused: !sp.Playing},
			Subtitle: sp.Artists, App: "Spotify"})
		return
	}
	fg := s.Launcher.Foreground()
	for _, e := range s.Watch.List() {
		if e.AppID == fg && time.Since(e.UpdatedAt) < 30*time.Second {
			app, _ := s.Catalog.Get(fg)
			writeJSON(w, np{NowPlaying: player.NowPlaying{Title: e.Title, Artwork: e.Artwork, Position: e.Position, Duration: e.Duration},
				Subtitle: e.Subtitle, App: app.Name})
			return
		}
	}
	writeJSON(w, nil)
}

func (s *Server) playerSeek(w http.ResponseWriter, r *http.Request) {
	var req struct{ Position float64 }
	if !readJSON(w, r, &req) {
		return
	}
	if !s.Player.Playing() {
		jsonErr(w, http.StatusConflict, "nothing is playing")
		return
	}
	_ = s.Player.Command("seek", max(0, req.Position), "absolute")
	ok(w)
}

// searchTV: "Search the TV" from the phone remote (typed or dictated). Hearth comes to the
// front and shows the results.
func (s *Server) searchTV(w http.ResponseWriter, r *http.Request) {
	var req struct{ Q string }
	if !readJSON(w, r, &req) {
		return
	}
	q := strings.TrimSpace(clip(req.Q, 200))
	if q == "" {
		jsonErr(w, http.StatusBadRequest, "nothing to search for")
		return
	}
	if s.Player.Playing() {
		s.Player.Stop()
	}
	_ = s.Launcher.Home()
	s.Bus.Publish("search", q)
	ok(w)
}

func (s *Server) currentProfile() profiles.Public {
	id := s.Profiles.Current().ID
	for _, p := range s.Profiles.List() {
		if p.ID == id {
			p.JellyfinUser = ""
			return p
		}
	}
	return profiles.Public{ID: id}
}

// normTitle compares titles loosely ("The Matrix" = "the matrix", "Amélie" = "Amelie" is not
// attempted): lower case, letters and digits only.
func normTitle(t string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(t) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// orderServices puts the services whose app is on Home first (keeping TMDB's order).
func orderServices(list []tmdb.Provider, installed []string) []tmdb.Provider {
	out := make([]tmdb.Provider, 0, len(list))
	for _, p := range list {
		if p.AppID != "" && slices.Contains(installed, p.AppID) {
			out = append(out, p)
		}
	}
	for _, p := range list {
		if p.AppID == "" || !slices.Contains(installed, p.AppID) {
			out = append(out, p)
		}
	}
	return out
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
