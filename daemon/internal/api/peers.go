package api

// The other Hearth TVs in the house: linking, sharing profiles and Continue watching, and
// moving what's playing from one TV to another.

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"hearth/internal/peers"
	"hearth/internal/profiles"
	"hearth/internal/watch"
)

// peerSnap is what one TV shares with the others.
type peerSnap struct {
	ID              string                   `json:"id"`
	Name            string                   `json:"name"`
	Profiles        []profiles.Shared        `json:"profiles"`
	ProfilesRemoved map[string]time.Time     `json:"profilesRemoved"`
	Watch           map[string]peerWatchSnap `json:"watch"` // per profile
}

type peerWatchSnap struct {
	Entries []watch.Entry        `json:"entries"`
	Removed map[string]time.Time `json:"removed"`
}

// movable is what can be handed over to another TV.
type movable struct {
	Kind     string  `json:"kind"` // jellyfin | app
	ID       string  `json:"id,omitempty"`
	Position float64 `json:"position,omitempty"`
	AppID    string  `json:"appId,omitempty"`
	URL      string  `json:"url,omitempty"`
	Title    string  `json:"title,omitempty"`
	Profile  string  `json:"profile,omitempty"`
	From     string  `json:"from,omitempty"`
}

type peerState struct {
	mu        sync.Mutex
	nudgeAt   time.Time
	nudging   bool
	jfPlaying string   // the Jellyfin item playing now
	pending   *movable // "move to another TV" chosen in the player, waiting for a TV
	pendingAt time.Time
}

func (s *Server) baseURL() string { return strings.TrimSuffix(s.remoteURL(), "/remote") }

// peerHello: who this TV is (public: other TVs ask before they're linked).
func (s *Server) peerHello(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, peers.Hello{ID: s.Peers.Self(), Name: s.Settings.Get().TVName, Version: s.Version})
}

// peerList: linked TVs (and whether they answer now) and unlinked ones nearby.
func (s *Server) peerList(w http.ResponseWriter, r *http.Request) {
	type linked struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Online bool   `json:"online"`
	}
	out := struct {
		Linked []linked      `json:"linked"`
		Nearby []peers.Hello `json:"nearby"`
	}{Linked: []linked{}, Nearby: []peers.Hello{}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, p := range s.Peers.List() {
		wg.Add(1)
		go func(p peers.Peer) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(r.Context(), 1500*time.Millisecond)
			var h peers.Hello
			_, err := s.Peers.Call(ctx, p.URL, "", "GET", peers.HelloPath, nil, &h)
			cancel()
			mu.Lock()
			out.Linked = append(out.Linked, linked{p.ID, p.Name, err == nil && h.ID == p.ID})
			mu.Unlock()
		}(p)
	}
	var found []peers.Hello
	if r.URL.Query().Get("nearby") != "0" { // the move menus only need the linked TVs
		found = s.Peers.Discover(r.Context())
	}
	wg.Wait()
	for _, h := range found {
		if _, ok := s.Peers.Get(h.ID); ok {
			s.Peers.Moved(h.ID, h.URL, h.Name)
			continue
		}
		out.Nearby = append(out.Nearby, h)
	}
	writeJSON(w, out)
}

// peerLinkStart: ask another TV to show a pairing code.
func (s *Server) peerLinkStart(w http.ResponseWriter, r *http.Request) {
	var req struct{ URL string }
	if !readJSON(w, r, &req) {
		return
	}
	var res struct{ ID string }
	if _, err := s.Peers.Call(r.Context(), req.URL, "", "POST", "/api/pair/start", map[string]string{"name": s.Settings.Get().TVName + " (TV)"}, &res); err != nil {
		jsonErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, map[string]string{"pairId": res.ID})
}

// peerLinkFinish: the code from the other TV's screen. Pairs both ways.
func (s *Server) peerLinkFinish(w http.ResponseWriter, r *http.Request) {
	var req struct{ URL, PairID, Code string }
	if !readJSON(w, r, &req) {
		return
	}
	ctx := r.Context()
	cookies, err := s.Peers.Call(ctx, req.URL, "", "POST", "/api/pair/finish", map[string]string{"id": req.PairID, "code": req.Code}, nil)
	token := peers.TokenFrom(cookies)
	if err != nil || token == "" {
		jsonErr(w, http.StatusForbidden, "That code didn't work: "+errText(err))
		return
	}
	// Now it pairs with us the same way, with a one-time invite.
	var them peers.Hello
	back := map[string]string{"id": s.Peers.Self(), "name": s.Settings.Get().TVName, "url": s.baseURL(), "invite": s.Pairs.Invite()}
	if _, err := s.Peers.Call(ctx, req.URL, token, "POST", "/api/peer/linkback", back, &them); err != nil {
		jsonErr(w, http.StatusBadGateway, "The other TV couldn't link back: "+err.Error())
		return
	}
	p := peers.Peer{ID: them.ID, Name: them.Name, URL: req.URL, Token: token}
	s.Peers.Put(p)
	go s.pullFrom(p)
	s.Bus.Publish("peers", nil)
	writeJSON(w, them)
}

func errText(err error) string {
	if err == nil {
		return "no answer"
	}
	return err.Error()
}

// peerLinkBack (from a TV that just paired with us): pair with it too.
func (s *Server) peerLinkBack(w http.ResponseWriter, r *http.Request) {
	var req struct{ ID, Name, URL, Invite string }
	if !readJSON(w, r, &req) {
		return
	}
	cookies, err := s.Peers.Call(r.Context(), req.URL, "", "POST", "/api/pair/accept", map[string]string{"invite": req.Invite, "name": s.Settings.Get().TVName + " (TV)"}, nil)
	token := peers.TokenFrom(cookies)
	if err != nil || token == "" {
		jsonErr(w, http.StatusBadGateway, "couldn't pair back: "+errText(err))
		return
	}
	p := peers.Peer{ID: req.ID, Name: req.Name, URL: req.URL, Token: token}
	s.Peers.Put(p)
	s.notice("Linked with "+req.Name, "Profiles and Continue watching are shared now.")
	s.Bus.Publish("peers", nil)
	go s.pullFrom(p)
	writeJSON(w, peers.Hello{ID: s.Peers.Self(), Name: s.Settings.Get().TVName, Version: s.Version})
}

func (s *Server) peerUnlink(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !readJSON(w, r, &req) {
		return
	}
	if p, ok := s.Peers.Get(req.ID); ok {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		_, _ = s.Peers.Call(ctx, p.URL, p.Token, "POST", "/api/peer/forget", map[string]string{"id": s.Peers.Self()}, nil)
		cancel()
	}
	s.Peers.Remove(req.ID)
	s.Bus.Publish("peers", nil)
	ok(w)
}

// peerForget: a TV unlinked itself from us.
func (s *Server) peerForget(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if readJSON(w, r, &req) {
		s.Peers.Remove(req.ID)
		s.Bus.Publish("peers", nil)
		ok(w)
	}
}

// --- sharing ---

func (s *Server) snapshot() peerSnap {
	snap := peerSnap{ID: s.Peers.Self(), Name: s.Settings.Get().TVName, Watch: map[string]peerWatchSnap{}}
	snap.Profiles, snap.ProfilesRemoved = s.Profiles.Snapshot()
	cur := s.Profiles.Current().ID
	for _, p := range snap.Profiles {
		var ws peerWatchSnap
		if p.ID == cur {
			ws.Entries, ws.Removed = s.Watch.Snapshot()
		} else if st, err := watch.Open(s.Profiles.WatchFile(p.ID)); err == nil {
			ws.Entries, ws.Removed = st.Snapshot()
		}
		snap.Watch[p.ID] = ws
	}
	return snap
}

func (s *Server) peerSync(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.snapshot()) }

// pullFrom takes another TV's profiles and history.
func (s *Server) pullFrom(p peers.Peer) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var snap peerSnap
	if _, err := s.Peers.Call(ctx, p.URL, p.Token, "GET", "/api/peer/sync", nil, &snap); err != nil {
		return
	}
	if snap.Name != "" && snap.Name != p.Name {
		s.Peers.Moved(p.ID, p.URL, snap.Name)
	}
	changed := s.Profiles.Merge(snap.Profiles, snap.ProfilesRemoved)
	cur := s.Profiles.Current().ID
	for pid, ws := range snap.Watch {
		if _, ok := s.Profiles.Get(pid); !ok {
			continue
		}
		if pid == cur {
			changed = s.Watch.Merge(ws.Entries, ws.Removed) || changed
			continue
		}
		file := s.Profiles.WatchFile(pid)
		_ = os.MkdirAll(filepath.Dir(file), 0o700)
		if st, err := watch.Open(file); err == nil {
			changed = st.Merge(ws.Entries, ws.Removed) || changed
		}
	}
	if changed {
		s.Bus.Publish("profiles", nil)
		s.Bus.Publish("continue", nil)
	}
}

// peerNudge: another TV changed something; fetch it.
func (s *Server) peerNudge(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !readJSON(w, r, &req) {
		return
	}
	if p, ok := s.Peers.Get(req.ID); ok {
		go s.pullFrom(p)
	}
	ok(w)
}

// Changed tells the linked TVs something here changed (at most every 10 s).
func (s *Server) Changed() {
	s.peer.mu.Lock()
	if s.peer.nudging {
		s.peer.mu.Unlock()
		return
	}
	wait := time.Until(s.peer.nudgeAt.Add(10 * time.Second))
	s.peer.nudging = true
	s.peer.mu.Unlock()
	go func() {
		if wait > 0 {
			time.Sleep(wait)
		} else {
			time.Sleep(2 * time.Second) // gather a burst of changes
		}
		s.peer.mu.Lock()
		s.peer.nudging, s.peer.nudgeAt = false, time.Now()
		s.peer.mu.Unlock()
		for _, p := range s.Peers.List() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_, _ = s.Peers.Call(ctx, p.URL, p.Token, "POST", "/api/peer/nudge", map[string]string{"id": s.Peers.Self()}, nil)
			cancel()
		}
	}()
}

// RunPeers keeps in step with the linked TVs: a full sync every 2 minutes.
func (s *Server) RunPeers(ctx context.Context) {
	t := time.NewTicker(2 * time.Minute)
	defer t.Stop()
	for {
		for _, p := range s.Peers.List() {
			s.pullFrom(p)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// --- moving what's playing ---

// current is what's playing here that another TV could carry on with.
func (s *Server) current() (*movable, bool) {
	prof := s.Profiles.Current().ID
	if n, ok := s.Player.Now(); ok {
		s.peer.mu.Lock()
		id := s.peer.jfPlaying
		s.peer.mu.Unlock()
		if id != "" {
			return &movable{Kind: "jellyfin", ID: id, Position: n.Position, Title: n.Title, Profile: prof}, true
		}
		return nil, false
	}
	s.peer.mu.Lock()
	pend, at := s.peer.pending, s.peer.pendingAt
	s.peer.mu.Unlock()
	if pend != nil && time.Since(at) < 3*time.Minute {
		return pend, true
	}
	if fg := s.Launcher.Foreground(); fg != "" && fg != "shell" && fg != "player" {
		app, _ := s.Catalog.Get(fg)
		m := &movable{Kind: "app", AppID: fg, URL: app.URL, Title: app.Name, Profile: prof}
		for _, e := range s.Watch.List() {
			if e.AppID == fg && time.Since(e.UpdatedAt) < 2*time.Hour {
				m.URL, m.Title = e.URL, e.Title
				break
			}
		}
		return m, true
	}
	return nil, false
}

// peerMove sends what's playing to another TV, then stops it here.
func (s *Server) peerMove(w http.ResponseWriter, r *http.Request) {
	var req struct{ To string }
	if !readJSON(w, r, &req) {
		return
	}
	p, found := s.Peers.Get(req.To)
	if !found {
		jsonErr(w, http.StatusNotFound, "That TV isn't linked")
		return
	}
	if s.canMoveSeamlessly() { // without a gap: it joins in step, then this TV leaves
		ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
		defer cancel()
		if err := s.moveTo(ctx, req.To); err != nil {
			jsonErr(w, http.StatusBadGateway, p.Name+": "+err.Error())
			return
		}
		ok(w)
		return
	}
	m, playing := s.current()
	if !playing {
		jsonErr(w, http.StatusConflict, "Nothing is playing to move")
		return
	}
	m.From = s.Settings.Get().TVName
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if _, err := s.Peers.Call(ctx, p.URL, p.Token, "POST", "/api/peer/play", m, nil); err != nil {
		jsonErr(w, http.StatusBadGateway, p.Name+": "+err.Error())
		return
	}
	s.peer.mu.Lock()
	s.peer.pending = nil
	s.peer.mu.Unlock()
	if m.Kind == "jellyfin" && s.Player.Playing() {
		s.Player.Stop()
	} else if m.Kind == "app" {
		s.Launcher.Close(m.AppID)
	}
	_ = s.Launcher.Home()
	s.notice("Moved to "+p.Name, m.Title)
	ok(w)
}

// peerPlay: another TV hands over what it was playing.
func (s *Server) peerPlay(w http.ResponseWriter, r *http.Request) {
	var m movable
	if !readJSON(w, r, &m) {
		return
	}
	if m.Profile != "" && m.Profile != s.Profiles.Current().ID {
		if _, ok := s.Profiles.Get(m.Profile); ok {
			_ = s.SwitchProfile(m.Profile) // the same person carries on
		}
	}
	var err error
	switch m.Kind {
	case "jellyfin":
		if !s.Jellyfin.Connected() {
			jsonErr(w, http.StatusConflict, "isn't signed in to Jellyfin")
			return
		}
		err = s.playJellyfinAt(m.ID, m.Position, true)
	case "app":
		s.wakeTV()
		err = s.openApp(m.AppID, m.URL)
	default:
		jsonErr(w, http.StatusBadRequest, "unknown kind")
		return
	}
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.notice("Continued from "+m.From, m.Title)
	ok(w)
}
