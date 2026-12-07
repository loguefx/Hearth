package api

// Watch Together between the Hearth TVs in the house (docs/ui/08-watch-together.md).
//
// One TV hosts. For what Hearth plays itself (Jellyfin, your own files, Live TV) the host is
// also the source: it serves the video at /party/stream/<key> and every TV, the host's own
// player included, plays that, so the house uses one Jellyfin session and one tuner. The
// party is a timeline (party.State) owned by the host; each TV keeps its player on it
// (partyFollow). Anyone's pause, play or seek goes to the host, which moves the timeline.
// Linked TVs hear about a party as soon as it starts (announce) and can join from Home.

import (
	"bufio"
	"cmp"
	"context"
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"hearth/internal/audio"
	"hearth/internal/config"
	"hearth/internal/party"
	"hearth/internal/peers"
	"hearth/internal/player"
	"hearth/internal/watch"
)

// partySource is what this TV is playing that a party can be made of.
type partySource struct {
	URL     string // web: the title's page in the streaming app
	Kind    string // jellyfin | local | live | web
	ID      string // Jellyfin item, file path, channel id
	Title   string
	Artwork string
}

type partyState struct {
	mu     sync.Mutex
	now    *partySource          // what the player is showing (if a party can be made of it)
	host   *hostParty            // we host
	follow *follower             // our player follows a party (ours or another TV's)
	nearby map[string]party.Ad   // parties on linked TVs, by host id
	runs   int                   // party player starts (an old player stopping is ignored)
	gone   map[string]*time.Time // members whose feed dropped: removed after a grace period
	subs   map[string][]byte     // subtitles made for phones, by party and track
}

type hostParty struct {
	view         party.View
	key          string
	src          partySource
	relay        *party.Relay
	startPending bool // the host's own player is still opening
	autoPaused   bool // paused because a TV is buffering (resumes by itself)
	waiting      map[string]bool
	subs         map[chan party.View]string // feeds to member TVs → member id
	realSink     string                     // music in every room: the TV's real sound output
	finished     bool                       // the film ended (nothing to pick up later)
	most         int                        // the most TVs that watched at once
	everyone     []party.Member             // every TV that took part, as last set
	restore      map[string]party.Member    // a picked-up party: each TV's settings from before
	code         string                     // friends' invite code ("" = not invited)
	friends      map[string]friend          // friends' TVs, by their token
}

// follower is one TV keeping its player on a party's timeline.
type follower struct {
	mu      sync.Mutex
	view    party.View
	offset  time.Duration // host clock − ours
	base    string        // the host's address ("" = we host)
	token   string        // our pairing with the host
	cancel  context.CancelFunc
	changed chan struct{} // a new view arrived
	run     int
	// what we last applied to the player
	speed   float64
	switch_ party.Member
	synced  bool   // reached the timeline once (from then on, buffering pauses the group)
	count   int    // TVs in the party, as last shown on the player's overlay
	settle  bool   // corrected something: fine-tune until within a millisecond
	pushed  string // the party as last sent to the player's overlay
	seq     int    // which of the party's videos the player has open
	wall    string // the video-wall tile as last applied
	web     bool   // a streaming app: its page keeps itself in step (/api/party/web)
	webSeen time.Time
	webAd   bool
	smooth  party.Smoother
	waitRp  bool // last "waiting" we reported
	ready   bool
}

// --- helpers ---

func (s *Server) partyNote(src *partySource) {
	s.pt.mu.Lock()
	s.pt.now = src
	s.pt.mu.Unlock()
}

func (s *Server) inParty() bool {
	s.pt.mu.Lock()
	defer s.pt.mu.Unlock()
	return s.pt.follow != nil
}

// partyView is the party this TV is in, as everyone sees it.
func (s *Server) partyView() (party.View, bool) {
	s.pt.mu.Lock()
	defer s.pt.mu.Unlock()
	if s.pt.host != nil {
		return s.pt.host.snapshot(), true
	}
	if f := s.pt.follow; f != nil {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.view, true
	}
	return party.View{}, false
}

func (h *hostParty) snapshot() party.View {
	v := h.view
	v.Members = append([]party.Member(nil), h.view.Members...)
	for i := range v.Members {
		v.Members[i].Waiting = h.waiting[v.Members[i].ID]
	}
	return v
}

func hostNow() int64 { return time.Now().UnixNano() }

// publish tells every member TV, this TV's screens and phones about a change. pt.mu held.
func (s *Server) publishLocked() {
	h := s.pt.host
	if h == nil {
		return
	}
	v := h.snapshot()
	h.most = max(h.most, len(v.Members))
	for _, m := range v.Members {
		if i := slices.IndexFunc(h.everyone, func(e party.Member) bool { return e.ID == m.ID }); i >= 0 {
			h.everyone[i] = m
		} else {
			h.everyone = append(h.everyone, m)
		}
	}
	for c := range h.subs {
		select { // keep only the newest
		case <-c:
		default:
		}
		c <- v
	}
	if f := s.pt.follow; f != nil && f.base == "" {
		f.setView(v)
	}
	go s.Bus.Publish("party", v)
}

func (f *follower) setView(v party.View) {
	f.mu.Lock()
	f.view = v
	f.mu.Unlock()
	select {
	case f.changed <- struct{}{}:
	default:
	}
}

func randHex(n int) string { return randKey()[:n] }

// --- hosting ---

// partyStart: host what's playing now.
func (s *Server) partyStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		App, URL, Title string // a streaming app's title, given (else: what's playing here)
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	var v party.View
	var err error
	if req.App != "" && req.URL != "" {
		if _, in := s.partyView(); in {
			s.endParty("")
		}
		v, err = s.hostWith(partySource{Kind: "web", ID: req.App, URL: req.URL, Title: cmp.Or(req.Title, req.App)}, 0)
	} else {
		v, err = s.hostParty()
	}
	if err != nil {
		jsonErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, v)
}

func (s *Server) hostParty() (party.View, error) {
	if v, ok := s.partyView(); ok {
		return v, nil // already in one
	}
	s.pt.mu.Lock()
	src := s.pt.now
	s.pt.mu.Unlock()
	n, playing := s.Player.Now()
	if src == nil || !playing || n.Title != src.Title {
		// A streaming app in front, on a title (its page said where): each TV opens it.
		if m, ok := s.current(); ok && m.Kind == "app" && m.URL != "" {
			if app, found := s.Catalog.Get(m.AppID); found && (app.Kind == "web" || app.Kind == "leanback") {
				return s.hostWith(partySource{Kind: "web", ID: m.AppID, URL: m.URL, Title: m.Title}, 0)
			}
		}
		return party.View{}, errors.New("Watch together starts from something playing: Jellyfin, your files, Live TV or a streaming app")
	}
	return s.hostWith(*src, n.Position)
}

// hostWith starts a party of src from pos (seconds).
func (s *Server) hostWith(src partySource, pos float64) (party.View, error) {
	st := s.Settings.Get()
	delay, auto := s.soundDelay()
	h := &hostParty{
		key: randKey(), src: src, startPending: true,
		waiting: map[string]bool{}, subs: map[chan party.View]string{},
		view: party.View{
			ID: randHex(12), HostID: s.Peers.Self(), HostName: st.TVName,
			Kind: src.Kind, Title: src.Title, Artwork: src.Artwork, Live: src.Kind == "live" || src.Kind == "room",
			State:   party.State{Pos: pos, At: hostNow()},
			Members: []party.Member{{ID: s.Peers.Self(), Name: st.TVName, Host: true, Video: true, Sound: true, Volume: 100, Delay: delay, DelayAuto: auto, CanHost: true}},
		},
	}
	if src.Kind != "local" { // (a file on this TV can't be carried on elsewhere)
		h.view.Source = src.ID
	}
	h.view.URL = src.URL
	if src.Kind == "jellyfin" {
		h.view.Server = st.Jellyfin.Server
	}
	h.view.Stream = "/party/stream/" + h.key
	if src.Kind == "live" {
		// One tuner for the whole house: open the channel once and relay it.
		s.Player.Stop()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		_, u, done, err := s.LiveTV.Play(ctx, src.ID)
		cancel()
		if err != nil {
			return party.View{}, err
		}
		if isHLS(u) { // (most internet channels): one copy, turned into a single stream for the relay
			if err := s.relayHLS(h, u, done); err != nil {
				done()
				return party.View{}, err
			}
		} else {
			h.relay = party.NewRelay(u, done)
			if err := h.relay.Start(); err != nil {
				done()
				return party.View{}, err
			}
		}
	}
	if src.Kind == "room" { // music in every room: this TV's own sound, captured
		sink, err := s.startRoomSound(h)
		if err != nil {
			return party.View{}, err
		}
		h.realSink = sink
	}
	s.pt.mu.Lock()
	s.pt.host = h
	s.pt.mu.Unlock()
	if err := s.followParty(h.view, "", ""); err != nil {
		s.endParty("")
		return party.View{}, err
	}
	go s.announceLoop(h.view.ID)
	s.Log.Info("hosting watch together", "title", src.Title, "kind", src.Kind)
	return h.view, nil
}

// endParty stops hosting (or leaves, when we're a member). why is told to the members.
func (s *Server) endParty(why string) {
	s.pt.mu.Lock()
	h := s.pt.host
	f := s.pt.follow
	s.pt.host, s.pt.follow = nil, nil
	if h != nil {
		pos := h.view.State.Expected(time.Now())
		go s.saveForLater(h, pos)
		h.view.Ended = true
		v := h.snapshot()
		for c := range h.subs {
			select {
			case <-c:
			default:
			}
			c <- v
		}
		go s.Bus.Publish("party", nil)
	}
	s.pt.mu.Unlock()
	if f != nil {
		f.cancel()
		s.restoreSwitches(f)
		if s.Player.Playing() {
			s.Player.Stop()
		}
	}
	if h != nil {
		if h.relay != nil {
			go h.relay.Stop()
		}
		go s.announce(party.Ad{ID: h.view.ID, HostID: h.view.HostID, Ended: true})
		s.Log.Info("watch together ended")
	}
	if f != nil && why != "" {
		s.notice(why, "")
	}
}

// partyStream serves the video to the TVs in the party (the key is the only way in).
func (s *Server) partyStream(w http.ResponseWriter, r *http.Request) {
	s.pt.mu.Lock()
	h := s.pt.host
	s.pt.mu.Unlock()
	if h == nil || subtle.ConstantTimeCompare([]byte(r.PathValue("key")), []byte(h.key)) != 1 {
		http.NotFound(w, r)
		return
	}
	switch h.src.Kind {
	case "live", "room":
		h.relay.ServeHTTP(w, r)
	case "local":
		http.ServeFile(w, r, h.src.ID)
	case "check":
		w.Header().Set("Content-Type", "audio/wav")
		http.ServeContent(w, r, "sound-check.wav", time.Time{}, party.NewSoundCheck())
	case "jellyfin":
		target, err := url.Parse(s.Jellyfin.StreamURL(h.src.ID))
		if err != nil {
			http.Error(w, "bad stream", http.StatusBadGateway)
			return
		}
		(&httputil.ReverseProxy{Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL = target
			pr.Out.Host = target.Host
			pr.Out.Header.Del("Cookie")
		}}).ServeHTTP(w, r)
	default:
		http.NotFound(w, r)
	}
}

// partyClock: the host's clock, for the members to line up with.
func (s *Server) partyClock(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]int64{"t": hostNow()})
}

// partyFeed: a member TV's connection to the host. The member is in the party while it's
// open; it gets the party every time something changes.
func (s *Server) partyFeed(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("member")
	p, linked := s.Peers.Get(id)
	fr, isFriend := friendFrom(r)
	if isFriend { // a friend's TV: its invite says who it is
		id, p, linked = fr.ID, peers.Peer{ID: fr.ID, Name: fr.Name}, true
	}
	if !linked {
		jsonErr(w, http.StatusForbidden, "only linked TVs can join")
		return
	}
	c := make(chan party.View, 1)
	s.pt.mu.Lock()
	h := s.pt.host
	if h == nil {
		s.pt.mu.Unlock()
		jsonErr(w, http.StatusNotFound, "the party has ended")
		return
	}
	if !slices.ContainsFunc(h.view.Members, func(m party.Member) bool { return m.ID == id }) {
		delay, _ := strconv.Atoi(r.URL.Query().Get("delay"))
		h.view.Members = append(h.view.Members, party.Member{ID: id, Name: p.Name, Video: true, Sound: true, Volume: 100,
			Delay: max(0, min(500, delay)), DelayAuto: r.URL.Query().Get("auto") == "1", CanHost: r.URL.Query().Get("canhost") == "1" && !isFriend,
			Friend: isFriend})
		if old, ok := h.restore[id]; ok { // a picked-up party: as this TV had it
			m := &h.view.Members[len(h.view.Members)-1]
			m.Video, m.Sound, m.Volume, m.Audio, m.Sub = old.Video, old.Sound, old.Volume, old.Audio, old.Sub
		}
		noteLocked(h, p.Name+" joined")
		s.Log.Info("joined watch together", "tv", p.Name)
		go s.announceNow("")
	}
	delete(s.pt.gone, id)
	h.subs[c] = id
	s.publishLocked()
	s.pt.mu.Unlock()

	defer func() {
		s.pt.mu.Lock()
		if s.pt.host == h {
			delete(h.subs, c)
			// Gone for good unless it reconnects within 10 s (a network hiccup).
			if s.pt.gone == nil {
				s.pt.gone = map[string]*time.Time{}
			}
			t := time.Now()
			s.pt.gone[id] = &t
			time.AfterFunc(10*time.Second, func() { s.dropMember(id, t) })
		}
		s.pt.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	fl, _ := w.(http.Flusher)
	send := func(v party.View) bool {
		b, _ := json.Marshal(v)
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return false
		}
		if fl != nil {
			fl.Flush()
		}
		return true
	}
	s.pt.mu.Lock()
	first := h.snapshot()
	s.pt.mu.Unlock()
	if !send(first) {
		return
	}
	keep := time.NewTicker(15 * time.Second)
	defer keep.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case v := <-c:
			if !send(v) || v.Ended {
				return
			}
		case <-keep.C:
			if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
		}
	}
}

func (s *Server) dropMember(id string, since time.Time) {
	s.pt.mu.Lock()
	defer s.pt.mu.Unlock()
	h := s.pt.host
	if h == nil || s.pt.gone[id] == nil || !s.pt.gone[id].Equal(since) {
		return // came back
	}
	delete(s.pt.gone, id)
	for _, m := range h.view.Members {
		if m.ID == id {
			noteLocked(h, m.Name+" left")
		}
	}
	h.view.Members = slices.DeleteFunc(h.view.Members, func(m party.Member) bool { return m.ID == id && !m.Host })
	s.setWaitingLocked(id, false, 0)
	s.publishLocked()
	if endIfEmptyLocked(h) {
		go s.endParty("")
		return
	}
	go s.announceNow("")
}

// --- the timeline (host) ---

// control moves the timeline. pt.mu held.
func (s *Server) controlLocked(action string, pos float64, by string) {
	h := s.pt.host
	if h == nil {
		return
	}
	now := time.Now()
	st := h.view.State
	switch action {
	case "pause":
		if st.Playing {
			h.view.State = party.State{Pos: st.Expected(now), At: now.UnixNano()}
			noteLocked(h, by+" paused")
		}
		h.autoPaused = false
	case "unpause", "play":
		if !st.Playing && !h.startPending {
			h.view.State = party.State{Playing: true, Pos: st.Pos, At: now.Add(300 * time.Millisecond).UnixNano()}
			noteLocked(h, by+" pressed play")
		}
		h.autoPaused = false
	case "toggle":
		if st.Playing {
			s.controlLocked("pause", 0, by)
		} else {
			s.controlLocked("play", 0, by)
		}
		return
	case "seek":
		h.view.State = party.State{Playing: st.Playing, Pos: max(0, pos), At: now.Add(500 * time.Millisecond).UnixNano()}
		if back := st.Expected(now) - pos; back > 5 && back < 15 {
			noteLocked(h, by+" went back "+strconv.Itoa(int(back+0.5))+" s")
		} else {
			noteLocked(h, by+" moved to "+clockText(pos))
		}
	default:
		return
	}
	s.publishLocked()
}

// setWaitingLocked: a TV is buffering (the group waits for it) or ready again; pos is
// where the host's own player is when it first opens (it fixes a live stream's start).
func (s *Server) setWaitingLocked(id string, waiting bool, pos float64) {
	h := s.pt.host
	if h == nil {
		return
	}
	now := time.Now()
	if id == h.view.HostID && h.startPending && !waiting {
		h.startPending = false
		if h.view.Live {
			h.view.State.Pos = pos
		}
		h.view.State = party.State{Playing: true, Pos: h.view.State.Pos, At: now.Add(400 * time.Millisecond).UnixNano()}
		s.publishLocked()
		return
	}
	if h.waiting[id] == waiting {
		return
	}
	if waiting {
		h.waiting[id] = true
		if h.view.State.Playing {
			h.view.State = party.State{Pos: h.view.State.Expected(now), At: now.UnixNano()}
			h.autoPaused = true
		}
	} else {
		delete(h.waiting, id)
		if h.autoPaused && len(h.waiting) == 0 {
			h.view.State = party.State{Playing: true, Pos: h.view.State.Pos, At: now.Add(500 * time.Millisecond).UnixNano()}
			h.autoPaused = false
		}
	}
	s.publishLocked()
}

// partyReport (from a member TV): buffering or not.
func (s *Server) partyReport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Member    string
		Waiting   bool
		Left      bool // it left the party
		Delay     *int // its sound delay changed (ms)
		DelayAuto bool
		CanHost   *bool // it could carry the party on
		InStep    bool  // it caught up with everyone
		SleepAt   *int64
		SleepEnd  bool
	}
	if !readJSON(w, r, &req) {
		return
	}
	if fr, ok := friendFrom(r); ok { // a friend's TV speaks only for itself
		req.Member, req.CanHost = fr.ID, nil
	}
	s.pt.mu.Lock()
	if h := s.pt.host; h != nil && (req.InStep || req.SleepAt != nil) {
		for i := range h.view.Members {
			m := &h.view.Members[i]
			if m.ID != req.Member {
				continue
			}
			if req.InStep {
				m.InStep = true
			}
			if req.SleepAt != nil {
				m.SleepAt, m.SleepEnd = *req.SleepAt, req.SleepEnd
			}
		}
		s.publishLocked()
	} else if h := s.pt.host; h != nil && req.CanHost != nil {
		for i := range h.view.Members {
			if h.view.Members[i].ID == req.Member {
				h.view.Members[i].CanHost = *req.CanHost
			}
		}
		s.publishLocked()
	} else if h := s.pt.host; h != nil && req.Delay != nil {
		for i := range h.view.Members {
			if h.view.Members[i].ID == req.Member {
				h.view.Members[i].Delay, h.view.Members[i].DelayAuto = *req.Delay, req.DelayAuto
			}
		}
		s.publishLocked()
	} else if h := s.pt.host; h != nil && req.Left && req.Member != h.view.HostID {
		for _, m := range h.view.Members {
			if m.ID == req.Member {
				noteLocked(h, m.Name+" left")
			}
		}
		h.view.Members = slices.DeleteFunc(h.view.Members, func(m party.Member) bool { return m.ID == req.Member })
		s.setWaitingLocked(req.Member, false, 0)
		s.publishLocked()
		if endIfEmptyLocked(h) {
			go s.endParty("")
		} else {
			go s.announceNow("")
		}
	} else {
		s.setWaitingLocked(req.Member, req.Waiting, 0)
	}
	s.pt.mu.Unlock()
	ok(w)
}

// --- following (every TV in the party, the host too) ---

// followParty starts this TV's player on the party and keeps it on the timeline.
func (s *Server) followParty(v party.View, base, token string) error {
	ctx, cancel := context.WithCancel(context.Background())
	f := &follower{view: v, base: base, token: token, cancel: cancel, changed: make(chan struct{}, 1), seq: v.Seq}
	if base != "" {
		off, err := s.measureHost(ctx, base, token)
		if err != nil {
			cancel()
			return err
		}
		f.offset = off
	}
	s.pt.mu.Lock()
	s.pt.runs++
	f.run = s.pt.runs
	s.pt.follow = f
	s.pt.mu.Unlock()
	if err := s.partyPlay(f); err != nil {
		s.pt.mu.Lock()
		if s.pt.follow == f {
			s.pt.follow = nil
		}
		s.pt.mu.Unlock()
		cancel()
		return err
	}
	go s.partyLoop(ctx, f)
	if base != "" {
		go s.partyClockLoop(ctx, f)
	}
	return nil
}

// measureHost compares our clock with the host's (best of 8 quick round trips).
func (s *Server) measureHost(ctx context.Context, base, token string) (time.Duration, error) {
	var samples []party.Sample
	for i := 0; i < 8; i++ {
		var out struct{ T int64 }
		sent := time.Now()
		c, cancel := context.WithTimeout(ctx, 2*time.Second)
		_, err := s.Peers.Call(c, base, token, "GET", "/api/party/clock", nil, &out)
		cancel()
		if err != nil {
			continue
		}
		samples = append(samples, party.Sample{Sent: sent, Received: time.Now(), Host: out.T})
	}
	off, rtt, ok := party.Offset(samples)
	if !ok {
		return 0, errors.New("can't reach the TV that's hosting")
	}
	s.Log.Info("watch together clock", "offset", off, "rtt", rtt)
	return off, nil
}

func (s *Server) partyClockLoop(ctx context.Context, f *follower) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if off, err := s.measureHost(ctx, f.base, f.token); err == nil {
				f.mu.Lock()
				f.offset = off
				f.mu.Unlock()
			}
		}
	}
}

// partyPlay opens the party's video on this TV, paused, about where the group is.
func (s *Server) partyPlay(f *follower) error {
	s.pt.mu.Lock()
	s.pt.runs++
	run := s.pt.runs
	s.pt.mu.Unlock()
	f.mu.Lock()
	f.run = run // (the previous video's player closing is no longer "this TV stopped")
	v, base, off := f.view, f.base, f.offset
	f.mu.Unlock()
	if base == "" {
		base = "http://127.0.0.1:" + s.Port
	}
	host := v.HostID == s.Peers.Self()
	if v.Kind == "web" { // a streaming app: open the title; the page keeps itself in step
		f.mu.Lock()
		f.web = true
		f.mu.Unlock()
		if host && s.Launcher.Foreground() == v.Source {
			return nil // (already open here)
		}
		if os.Getenv("HEARTH_WEB_TEST") != "" {
			return nil // (tests open the page themselves)
		}
		s.wakeTV()
		return s.openApp(v.Source, v.URL)
	}
	opts := []string{"--cache=yes"}
	start := 0.0
	if host && v.Kind == "room" {
		s.pt.mu.Lock()
		if h := s.pt.host; h != nil && h.realSink != "" { // (not into the capture itself)
			opts = append(opts, "--audio-device=pulse/"+h.realSink)
		}
		s.pt.mu.Unlock()
	}
	if v.Live {
		opts = append(opts, "--rebase-start-time=no") // every TV sees the broadcast's own clock
	} else {
		start = v.State.Expected(time.Now().Add(off))
		if v.State.Playing {
			start += party.SeekLead
		}
	}
	h := s.hostSource()
	s.wakeTV()
	return s.Player.Play(player.Request{
		URL: base + v.Stream, Title: v.Title, Artwork: v.Artwork, Live: v.Live,
		Start: start, Paused: true, Options: opts,
		Extras:    &player.Extras{Together: true},
		OnMessage: s.overlayMessage,
		OnProgress: func(pos, dur float64, paused bool) {
			if host && h != nil {
				s.partyRecord(*h, pos, dur, paused, false)
			}
		},
		OnStop: func(pos, dur float64) {
			if host && h != nil {
				s.partyRecord(*h, pos, dur, false, true)
			}
			s.pt.mu.Lock()
			f := s.pt.follow
			s.pt.mu.Unlock()
			current := false
			if f != nil {
				f.mu.Lock()
				current = f.run == run
				f.mu.Unlock()
			}
			if current && !v.Live && dur > 0 && pos >= dur-1.5 { // the video ended (not Back)
				if host {
					go s.hostVideoEnded() // the next one, or the end of the party
				}
				return // members wait for what the host does next
			}
			if current { // Back / Stop on this TV: it stops watching (a host keeps serving the others)
				if host {
					s.hostStopViewing()
				} else {
					s.leaveParty()
				}
			}
		},
	})
}

func (s *Server) hostSource() *partySource {
	s.pt.mu.Lock()
	defer s.pt.mu.Unlock()
	if s.pt.host == nil {
		return nil
	}
	src := s.pt.host.src
	return &src
}

// partyRecord keeps Continue watching (and Jellyfin's "played") for the host's profile:
// the party counts as one viewing, written once, by the host.
func (s *Server) partyRecord(src partySource, pos, dur float64, paused, stopped bool) {
	switch src.Kind {
	case "jellyfin":
		phase := "progress"
		if stopped {
			phase = "stop"
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = s.Jellyfin.Report(ctx, phase, src.ID, pos, paused)
		cancel()
	case "local":
		st := s.Settings.Get()
		if !st.HistoryEnabled || slices.Contains(st.HistoryOff, "local-files") || pos < 10 {
			return
		}
		s.Watch.Upsert(watch.Entry{ID: watch.Key("local-files", src.ID), AppID: "local-files", Title: src.Title,
			URL: src.ID, Position: pos, Duration: dur, Exact: true, Source: "local"})
	}
}

// partyLoop keeps the player on the timeline: every quarter second, and at once on a change.
func (s *Server) partyLoop(ctx context.Context, f *follower) {
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-f.changed:
		}
		if !s.partyStep(ctx, f) {
			return
		}
	}
}

func (s *Server) mpvFloat(prop string) (float64, bool) {
	var v float64
	err := s.playerGet(prop, &v)
	return v, err == nil
}

func (s *Server) mpvBool(prop string) bool {
	var v bool
	_ = s.playerGet(prop, &v)
	return v
}

func (s *Server) playerGet(prop string, out any) error {
	raw, err := s.Player.Get(prop)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(raw)
	return json.Unmarshal(b, out)
}

// partyStep puts the player on the timeline once. false: the party is over for this TV.
func (s *Server) partyStep(ctx context.Context, f *follower) bool {
	f.mu.Lock()
	v, off := f.view, f.offset
	f.mu.Unlock()
	if v.Ended {
		s.pt.mu.Lock()
		mine := s.pt.follow == f
		s.pt.mu.Unlock()
		if mine {
			go s.endParty(v.HostName + " ended Watch together")
		}
		return false
	}
	if v.Seq != f.seq { // the party moved on to the next video: open it
		f.seq = v.Seq
		f.ready, f.synced, f.settle, f.pushed, f.wall = false, false, false, "", ""
		f.mu.Lock()
		f.switch_ = party.Member{}
		f.mu.Unlock()
		f.smooth.Reset()
		if err := s.partyPlay(f); err != nil {
			s.Log.Warn("watch together: couldn't open the next video", "err", err)
		}
		return true
	}
	if v.Kind == "web" {
		return s.webStep(f, v)
	}
	if !s.Player.Playing() {
		return true // opening
	}
	// The sound's position: it moves smoothly (the picture's moves a frame at a time) and
	// it's what you hear when two TVs are in earshot. The picture's when there's no sound.
	t0 := time.Now()
	pos, ok := s.mpvFloat("audio-pts")
	t1 := time.Now()
	if !ok {
		t0 = time.Now()
		pos, ok = s.mpvFloat("time-pos")
		t1 = time.Now()
	}
	if !ok {
		return true // still opening
	}
	s.applySwitches(f, v) // (once the video is open: its soundtracks exist only then)
	paused := s.mpvBool("pause")
	buffering := s.mpvBool("paused-for-cache") || s.mpvBool("seeking")
	s.pushOverlay(f, v)
	if !f.ready && !buffering {
		f.ready = true
		if f.base == "" {
			go s.loadTracks()
		}
		s.report(f, false, pos) // the host's first "ready" starts the party
	}
	if f.synced && buffering != f.waitRp {
		f.waitRp = buffering
		s.report(f, buffering, pos)
	}
	if buffering {
		if os.Getenv("HEARTH_PARTY_DEBUG") != "" {
			s.Log.Info("party step: buffering", "pos", pos, "paused", paused)
		}
		return true
	}
	now := t0.Add(t1.Sub(t0) / 2).Add(off) // host clock at the moment pos was read
	plan := party.Plan
	if v.Live {
		plan = party.PlanLive
	}
	// Play early by this TV's sound delay, so its speakers sound with everyone else's.
	timeline := v.State
	for _, m := range v.Members {
		if m.ID == s.Peers.Self() {
			timeline = timeline.Early(time.Duration(m.Delay) * time.Millisecond)
		}
	}
	// Decide on the last couple of seconds of readings, not one (they jitter by a few ms).
	raw := party.Diff(timeline, now, pos)
	if paused && !v.State.Playing {
		f.smooth.Reset()
	}
	d, sure := f.smooth.Add(timeline, raw)
	if !sure && v.State.Playing && !paused {
		return true
	}
	if sure {
		pos += d - raw // the steady reading
	}
	st := plan(timeline, now, pos, paused)
	if dbg := os.Getenv("HEARTH_PARTY_DEBUG"); dbg != "" {
		s.Log.Info("party step", "pos", pos, "want", timeline.Expected(now), "paused", paused, "buffering", buffering, "step", fmt.Sprintf("%+v", st))
	}
	if st.Seek || st.Pause || st.Unpause {
		f.smooth.Reset()
	}
	if st.Seek {
		f.synced, f.settle = false, true
		_ = s.Player.Command("set_property", "pause", true)
		_ = s.Player.Command("seek", st.SeekTo, "absolute+exact")
		return true
	}
	if st.Pause {
		_ = s.Player.Command("set_property", "pause", true)
	}
	// Once catching up, keep at it until within a millisecond (not just "close enough"):
	// two rooms in earshot shouldn't be even a few ms apart.
	d = party.Diff(timeline, now, pos)
	if st.Pause || st.Unpause || st.Speed != 1 {
		f.settle = true
	}
	if f.settle && st.Speed == 1 && !st.Pause && !st.Unpause && !paused && v.State.Playing {
		if math.Abs(d) > party.Settle {
			st.Speed = party.Nudge(d)
		} else {
			f.settle = false
		}
	}
	if st.Speed != 0 && st.Speed != 1 && !st.Pause && !st.Unpause && !paused {
		// Run faster or slower for exactly as long as the gap needs, then back to normal and
		// measure again. (Steering by feedback overshoots: the readings lag, and the speakers
		// hear a speed change only after the sound already queued for them. That delay hits
		// the start and the end of a timed correction alike, so it cancels out.)
		run := time.Duration(math.Abs(d) / math.Abs(st.Speed-1) * float64(time.Second))
		_ = s.Player.Command("set_property", "speed", st.Speed)
		f.speed = st.Speed
		aborted := false
		select {
		case <-ctx.Done():
			return false
		case <-f.changed: // the group did something meanwhile
			aborted = true
		case <-time.After(run):
		}
		_ = s.Player.Command("set_property", "speed", 1.0)
		f.speed = 1
		f.smooth.Reset() // the readings from before don't apply any more
		if aborted {
			select {
			case f.changed <- struct{}{}:
			default:
			}
		}
		return true
	}
	if f.speed != 1 {
		_ = s.Player.Command("set_property", "speed", 1.0)
		f.speed = 1
	}
	if st.Unpause {
		if st.Wait > 0 {
			if st.Wait > 10*time.Second {
				return true
			}
			select {
			case <-ctx.Done():
				return false
			case <-f.changed: // the group did something meanwhile: look again
				select {
				case f.changed <- struct{}{}:
				default:
				}
				return true
			case <-time.After(st.Wait):
			}
		}
		_ = s.Player.Command("set_property", "pause", false)
	}
	if v.State.Playing && st.Wait == 0 && !st.Pause && !f.synced {
		f.synced = true
		s.reportInStep(f)
	}
	return true
}

// report tells the host this TV is buffering (or ready again).
func (s *Server) report(f *follower, waiting bool, pos float64) {
	f.mu.Lock()
	base, token := f.base, f.token
	f.mu.Unlock()
	if base == "" {
		s.pt.mu.Lock()
		s.setWaitingLocked(s.Peers.Self(), waiting, pos)
		s.pt.mu.Unlock()
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, _ = s.Peers.Call(ctx, base, token, "POST", "/api/party/report", map[string]any{"member": s.Peers.Self(), "waiting": waiting}, nil)
	}()
}

// applySwitches: this TV's Video / Sound / volume, as set from any TV or phone.
func (s *Server) applySwitches(f *follower, v party.View) {
	var me party.Member
	for _, m := range v.Members {
		if m.ID == s.Peers.Self() {
			me = m
		}
	}
	if me.ID == "" {
		return // not added yet
	}
	f.mu.Lock()
	was := f.switch_
	f.switch_ = me
	f.mu.Unlock()
	first := was.ID == ""
	if first || me.Sound != was.Sound {
		_ = s.Player.Command("set_property", "mute", !me.Sound)
	}
	if first || me.Volume != was.Volume {
		_ = s.Player.Command("set_property", "volume", me.Volume)
	}
	if first || me.Video != was.Video {
		vid := "auto"
		if !me.Video {
			vid = "no" // nothing to decode, and the screen goes dark
		}
		_ = s.Player.Command("set_property", "vid", vid)
		if !first || !me.Video {
			_ = s.Launcher.Screen(me.Video)
		}
	}
	if first && me.Audio > 0 || !first && me.Audio != was.Audio {
		if me.Audio > 0 {
			_ = s.Player.Command("set_property", "aid", me.Audio)
		} else {
			_ = s.Player.Command("set_property", "aid", "auto")
		}
	}
	if first && me.Sub != 0 || !first && me.Sub != was.Sub {
		switch {
		case me.Sub > 0:
			_ = s.Player.Command("set_property", "sid", me.Sub)
		case me.Sub < 0:
			_ = s.Player.Command("set_property", "sid", "no")
		default:
			_ = s.Player.Command("set_property", "sid", "auto")
		}
	}
	// Video wall: zoom into this TV's tile.
	if key := fmt.Sprint(v.WallCols, v.WallRows, me.WallCol, me.WallRow); key != f.wall {
		f.wall = key
		z, x, y := party.WallView(v.WallCols, v.WallRows, me.WallCol, me.WallRow)
		_ = s.Player.Command("set_property", "video-zoom", z)
		_ = s.Player.Command("set_property", "video-pan-x", x)
		_ = s.Player.Command("set_property", "video-pan-y", y)
	}
	if n := len(v.Members); n != f.count {
		f.count = n
		_ = s.Player.Command("script-message", "hearth-together", strconv.Itoa(n))
	}
}

// restoreSwitches: the screen comes back on when the party ends for this TV.
func (s *Server) restoreSwitches(f *follower) {
	f.mu.Lock()
	sw := f.switch_
	f.mu.Unlock()
	if sw.ID != "" && !sw.Video {
		_ = s.Launcher.Screen(true)
	}
}

// partyAsk: the viewer's pause / play / seek on this TV (remote, overlay, phone) goes to
// the group.
func (s *Server) partyAsk(args []string) {
	if len(args) == 0 {
		return
	}
	pos := 0.0
	if len(args) > 1 {
		pos, _ = strconv.ParseFloat(args[1], 64)
	}
	_ = s.partyControl(args[0], pos)
}

func (s *Server) partyControl(action string, pos float64) error {
	s.pt.mu.Lock()
	if s.pt.host != nil {
		s.controlLocked(action, pos, s.Settings.Get().TVName)
		s.pt.mu.Unlock()
		return nil
	}
	f := s.pt.follow
	s.pt.mu.Unlock()
	if f == nil {
		return errors.New("not watching together")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := s.Peers.Call(ctx, f.base, f.token, "POST", "/api/party/control", map[string]any{"action": action, "pos": pos, "by": s.Settings.Get().TVName}, nil)
	return err
}

// --- joining another TV's party ---

// joinParty: follow the party a linked TV is hosting.
func (s *Server) joinParty(hostID string) error {
	if hostID == s.Peers.Self() {
		return s.rejoinOwn()
	}
	p, ok := s.Peers.Get(hostID)
	if !ok {
		return errors.New("that TV isn't linked")
	}
	return s.joinWith(p)
}

// joinWith joins the party hosted at p (a linked TV, or a friend's, through its invite).
func (s *Server) joinWith(p peers.Peer) error {
	hostID := p.ID
	if v, in := s.partyView(); in {
		if v.HostID == hostID {
			return nil
		}
		s.endParty("")
	}
	ctx, cancel := context.WithCancel(context.Background())
	views := make(chan party.View, 1) // always the newest: nothing is lost while we join
	errc := make(chan error, 1)
	go s.readFeed(ctx, p, views, errc)
	var v party.View
	select {
	case v = <-views:
	case err := <-errc:
		cancel()
		return err
	case <-time.After(10 * time.Second):
		cancel()
		return errors.New(p.Name + " didn't answer")
	}
	if v.Ended {
		cancel()
		return errors.New("that party has ended")
	}
	if v.Kind == "web" { // a streaming app: this TV needs it
		if !slices.Contains(s.Settings.Get().Installed, v.Source) {
			cancel()
			name := v.Source
			if a, ok := s.Catalog.Get(v.Source); ok {
				name = a.Name
			}
			return errors.New("This TV doesn't have " + name + ": add it from the app store and sign in, then join")
		}
	}
	if err := s.followParty(v, p.URL, p.Token); err != nil {
		cancel()
		return err
	}
	s.pt.mu.Lock()
	f := s.pt.follow
	inner := f.cancel
	f.cancel = func() { inner(); cancel() }
	s.pt.mu.Unlock()
	go func() { // hand the host's updates to our player
		for {
			select {
			case <-ctx.Done():
				return
			case v := <-views:
				f.setView(v)
				s.Bus.Publish("party", v)
			}
		}
	}()
	go s.Bus.Publish("party", v)
	go s.reportSleep() // (its sleep timer, for everyone's list)
	go func() {        // now that we know what's playing: could we carry it on?
		can := s.canCarryOn(v)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = s.Peers.Call(ctx, p.URL, p.Token, "POST", "/api/party/report", map[string]any{"member": s.Peers.Self(), "canHost": can}, nil)
	}()
	s.Log.Info("joined watch together", "host", p.Name)
	return nil
}

// readFeed reads the host's party feed, reconnecting after a hiccup; after 10 s without
// the host this TV leaves.
func (s *Server) readFeed(ctx context.Context, p peers.Peer, views chan party.View, errc chan<- error) {
	client := &http.Client{} // no timeout: the feed stays open
	lost := time.Time{}
	sentFirst := false
	for ctx.Err() == nil {
		delay, auto := s.soundDelay()
		q := url.Values{"member": {s.Peers.Self()}, "delay": {strconv.Itoa(delay)}}
		if auto {
			q.Set("auto", "1")
		}
		if v, in := s.partyView(); in && s.canCarryOn(v) { // (a reconnect: we know the party)
			q.Set("canhost", "1")
		}
		req, _ := http.NewRequestWithContext(ctx, "GET", strings.TrimSuffix(p.URL, "/")+"/api/party/feed?"+q.Encode(), nil)
		req.AddCookie(&http.Cookie{Name: "sb_token", Value: p.Token})
		resp, err := client.Do(req)
		if err == nil && resp.StatusCode == http.StatusOK {
			lost = time.Time{}
			sc := bufio.NewScanner(resp.Body)
			sc.Buffer(make([]byte, 64<<10), 1<<20)
			for sc.Scan() {
				line, isData := strings.CutPrefix(sc.Text(), "data: ")
				if !isData {
					continue
				}
				var v party.View
				if json.Unmarshal([]byte(line), &v) != nil {
					continue
				}
				sentFirst = true
				select { // replace an update nobody has taken yet
				case <-views:
				default:
				}
				views <- v
				if v.Ended {
					resp.Body.Close()
					return
				}
			}
			resp.Body.Close()
		} else if resp != nil {
			var e struct{ Error string }
			_ = json.NewDecoder(resp.Body).Decode(&e)
			resp.Body.Close()
			if !sentFirst {
				errc <- errors.New(p.Name + ": " + e.Error)
				return
			}
			if resp.StatusCode == http.StatusNotFound { // the party ended while we were away
				s.partyLost(p)
				return
			}
		} else if !sentFirst {
			errc <- fmt.Errorf("can't reach %s", p.Name)
			return
		}
		if ctx.Err() != nil {
			return
		}
		if lost.IsZero() {
			lost = time.Now()
		} else if time.Since(lost) > 5*time.Second {
			s.partyLost(p)
			return
		}
		time.Sleep(time.Second)
	}
}

func (s *Server) partyLost(host peers.Peer) {
	s.pt.mu.Lock()
	f := s.pt.follow
	in := f != nil && s.pt.host == nil
	delete(s.pt.nearby, host.ID) // don't offer a party that's gone
	s.pt.mu.Unlock()
	s.Bus.Publish("party-nearby", nil)
	if !in {
		return
	}
	// Carry on without it: the TV that joined first (among those that can open the video
	// themselves) hosts now, from where everyone was; the others join it.
	f.mu.Lock()
	v, off := f.view, f.offset
	f.mu.Unlock()
	next := v.Successor(host.ID)
	pos := v.State.Expected(time.Now().Add(off))
	self := s.Peers.Self()
	if next == self {
		s.endParty("")
		src := partySource{Kind: v.Kind, ID: v.Source, URL: v.URL, Title: v.Title, Artwork: v.Artwork}
		if _, err := s.hostWith(src, pos); err != nil {
			s.notice("Lost "+host.Name+" — Watch together stopped", err.Error())
			_ = s.Launcher.Home()
			return
		}
		s.notice("Lost "+host.Name, "This TV is hosting Watch together now")
		return
	}
	if _, linked := s.Peers.Get(next); next == "" || !linked {
		s.endParty("Lost " + host.Name + " — Watch together stopped")
		_ = s.Launcher.Home()
		return
	}
	s.endParty("")
	go func() { // the new host needs a moment to open the video
		for i := 0; i < 20; i++ {
			time.Sleep(time.Second)
			if err := s.joinParty(next); err == nil {
				if p, ok := s.Peers.Get(next); ok {
					s.notice("Lost "+host.Name, p.Name+" is hosting Watch together now")
				}
				return
			}
		}
		s.notice("Lost "+host.Name+" — Watch together stopped", "")
		_ = s.Launcher.Home()
	}()
}

func (s *Server) leaveParty() {
	s.pt.mu.Lock()
	host := s.pt.host != nil
	s.pt.mu.Unlock()
	if host {
		s.hostStopViewing()
		if s.Player.Playing() {
			s.Player.Stop()
		}
		_ = s.Launcher.Home()
		return
	}
	s.pt.mu.Lock()
	f := s.pt.follow
	s.pt.mu.Unlock()
	if f != nil && f.base != "" { // tell the host straight away (it would notice in 10 s)
		go func(base, token string) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_, _ = s.Peers.Call(ctx, base, token, "POST", "/api/party/report", map[string]any{"member": s.Peers.Self(), "left": true}, nil)
		}(f.base, f.token)
	}
	s.endParty("")
	_ = s.Launcher.Home()
}

// --- telling the other TVs ---

func (s *Server) announceLoop(id string) {
	for s.announceNow(id) {
		time.Sleep(time.Minute)
	}
}

// announceNow tells the linked TVs about the party we host (who's in it changed, or the
// once-a-minute reminder). false: it has ended.
func (s *Server) announceNow(id string) bool {
	s.pt.mu.Lock()
	h := s.pt.host
	var ad party.Ad
	if h != nil && (id == "" || h.view.ID == id) {
		ad = party.Ad{ID: h.view.ID, HostID: h.view.HostID, HostName: h.view.HostName, Title: h.view.Title, Artwork: h.view.Artwork, Count: len(h.view.Members)}
	}
	s.pt.mu.Unlock()
	if ad.ID == "" {
		return false
	}
	s.announce(ad)
	return true
}

func (s *Server) announce(ad party.Ad) {
	var wg sync.WaitGroup
	for _, p := range s.Peers.List() {
		wg.Add(1)
		go func(p peers.Peer) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_, _ = s.Peers.Call(ctx, p.URL, p.Token, "POST", "/api/party/announce", ad, nil)
		}(p)
	}
	wg.Wait()
}

// partyAnnounce (from a linked TV): it's hosting, or it stopped.
func (s *Server) partyAnnounce(w http.ResponseWriter, r *http.Request) {
	var ad party.Ad
	if !readJSON(w, r, &ad) {
		return
	}
	if _, linked := s.Peers.Get(ad.HostID); !linked {
		jsonErr(w, http.StatusForbidden, "not linked")
		return
	}
	s.pt.mu.Lock()
	if s.pt.nearby == nil {
		s.pt.nearby = map[string]party.Ad{}
	}
	_, known := s.pt.nearby[ad.HostID]
	if ad.Ended {
		delete(s.pt.nearby, ad.HostID)
	} else {
		ad.Seen = time.Now()
		s.pt.nearby[ad.HostID] = ad
	}
	s.pt.mu.Unlock()
	s.Bus.Publish("party-nearby", nil)
	if !ad.Ended && !known && s.Player.Playing() && !s.inParty() {
		s.toast(ad.HostName+" is hosting "+ad.Title, "Join from Home")
	}
	ok(w)
}

func (s *Server) nearbyParties() []party.Ad {
	s.pt.mu.Lock()
	defer s.pt.mu.Unlock()
	out := []party.Ad{}
	mine := ""
	if s.pt.host != nil {
		mine = s.pt.host.view.ID
	} else if s.pt.follow != nil {
		s.pt.follow.mu.Lock()
		mine = s.pt.follow.view.ID
		s.pt.follow.mu.Unlock()
	}
	for id, ad := range s.pt.nearby {
		if time.Since(ad.Seen) > 3*time.Minute {
			delete(s.pt.nearby, id)
			continue
		}
		if ad.ID == mine {
			continue // the one we're in
		}
		out = append(out, ad)
	}
	slices.SortFunc(out, func(a, b party.Ad) int { return strings.Compare(a.HostName, b.HostName) })
	return out
}

// --- API for the TV's screens, phones and browsers ---

// partyGet: the party this TV is in (if any), parties nearby, TVs that could be added.
func (s *Server) partyGet(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"nearby": s.nearbyParties()}
	v, in := s.partyView()
	if in {
		v.Stream = ""
		out["party"] = v
	}
	type tv struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	addable := []tv{}
	for _, p := range s.Peers.List() {
		if in && slices.ContainsFunc(v.Members, func(m party.Member) bool { return m.ID == p.ID }) {
			continue
		}
		addable = append(addable, tv{p.ID, p.Name})
	}
	out["tvs"] = addable
	s.pt.mu.Lock()
	out["canHost"] = !in && s.pt.now != nil && s.Player.Playing()
	s.pt.mu.Unlock()
	if m, ok := s.current(); !in && ok && m.Kind == "app" && m.URL != "" { // a streaming app, on a title
		out["canHost"], out["app"] = true, m.AppID
	}
	out["me"] = s.Peers.Self()
	out["saved"] = s.savedParties()
	out["soundDelay"], out["soundDelayAuto"] = s.soundDelay()
	writeJSON(w, out)
}

// partyAdd: bring another TV in (it wakes and joins).

func (s *Server) forwardToHost(ctx context.Context, path string, body any) error {
	s.pt.mu.Lock()
	f := s.pt.follow
	s.pt.mu.Unlock()
	if f == nil || f.base == "" {
		return errors.New("not watching together")
	}
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	_, err := s.Peers.Call(c, f.base, f.token, "POST", path, body, nil)
	if err != nil && strings.HasSuffix(f.base, "/party/f") && strings.Contains(err.Error(), "404") {
		return errors.New("Friends can pause, play, seek and set their own TV; the host's house does the rest")
	}
	return err
}

// partyInvite (from the hosting TV): join its party now.
func (s *Server) partyInvite(w http.ResponseWriter, r *http.Request) {
	var req struct{ Host string }
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.joinParty(req.Host); err != nil {
		jsonErr(w, http.StatusConflict, err.Error())
		return
	}
	ok(w)
}

// partyJoin: join a party a linked TV is hosting (Home's "Join").
func (s *Server) partyJoin(w http.ResponseWriter, r *http.Request) {
	var req struct{ Host string }
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.joinParty(req.Host); err != nil {
		jsonErr(w, http.StatusConflict, err.Error())
		return
	}
	ok(w)
}

func (s *Server) partyLeave(w http.ResponseWriter, r *http.Request) {
	s.leaveParty()
	ok(w)
}

// partyControlAPI: play, pause, seek for the whole party (from any TV, phone or browser).
func (s *Server) partyControlAPI(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string
		Pos    float64
		By     string // the TV it was pressed on (from another TV)
	}
	if !readJSON(w, r, &req) {
		return
	}
	if fr, ok := friendFrom(r); ok {
		req.By = fr.Name
	}
	s.pt.mu.Lock()
	if s.pt.host != nil && req.By != "" {
		s.controlLocked(req.Action, req.Pos, req.By)
		s.pt.mu.Unlock()
		ok(w)
		return
	}
	s.pt.mu.Unlock()
	if err := s.partyControl(req.Action, req.Pos); err != nil {
		jsonErr(w, http.StatusConflict, err.Error())
		return
	}
	ok(w)
}

// partySwitch: a TV's Video / Sound / volume (any TV, phone or browser can set any TV's).

// --- sound delay ---

// soundDelay is how late this TV's sound comes out (ms): the sound check's value, or what
// the TV reports over HDMI.
func (s *Server) soundDelay() (ms int, auto bool) {
	if d := s.Settings.Get().SoundDelay; d != nil {
		return *d, false
	}
	return int(audio.OutputDelay().Milliseconds()), true
}

// setMemberDelay changes a TV's sound delay: this TV's directly, another TV's by asking it
// (through the host when we're a member).
func (s *Server) setMemberDelay(ctx context.Context, member string, delay *int, auto bool) error {
	if member == s.Peers.Self() {
		s.setMyDelay(delay, auto)
		return nil
	}
	s.pt.mu.Lock()
	hosting := s.pt.host != nil
	s.pt.mu.Unlock()
	body := map[string]any{"delay": delay, "auto": auto}
	if !hosting {
		return s.forwardToHost(ctx, "/api/party/switch", map[string]any{"member": member, "delay": delay, "delayAuto": auto})
	}
	p, ok := s.Peers.Get(member)
	if !ok {
		return errors.New("That TV isn't linked")
	}
	c, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, err := s.Peers.Call(c, p.URL, p.Token, "POST", "/api/party/mydelay", body, nil)
	return err
}

// partyMyDelay (from the host): set this TV's sound delay.
func (s *Server) partyMyDelay(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Delay *int
		Auto  bool
	}
	if !readJSON(w, r, &req) {
		return
	}
	s.setMyDelay(req.Delay, req.Auto)
	ok(w)
}

// setMyDelay saves this TV's sound delay and tells the party.
func (s *Server) setMyDelay(delay *int, auto bool) {
	_, _ = s.Settings.Update(func(st *config.Settings) error {
		if auto || delay == nil {
			st.SoundDelay = nil
		} else {
			d := max(0, min(500, *delay))
			st.SoundDelay = &d
		}
		return nil
	})
	ms, isAuto := s.soundDelay()
	s.pt.mu.Lock()
	if h := s.pt.host; h != nil {
		for i := range h.view.Members {
			if h.view.Members[i].ID == s.Peers.Self() {
				h.view.Members[i].Delay, h.view.Members[i].DelayAuto = ms, isAuto
			}
		}
		s.publishLocked()
		s.pt.mu.Unlock()
		return
	}
	f := s.pt.follow
	s.pt.mu.Unlock()
	if f != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_, _ = s.Peers.Call(ctx, f.base, f.token, "POST", "/api/party/report",
				map[string]any{"member": s.Peers.Self(), "delay": ms, "delayAuto": isAuto}, nil)
		}()
	}
}

// partySoundCheck: every TV (or the ones listed) plays the same clicks in step, to line up
// their sound delays by ear.

// --- notes, hand-over, the overlay ---

// noteLocked: what just happened, for every TV's corner badge.
func noteLocked(h *hostParty, text string) {
	h.view.Note, h.view.NoteAt = text, time.Now().UnixMilli()
}

func clockText(sec float64) string {
	t := int(sec)
	if t >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", t/3600, t/60%60, t%60)
	}
	return fmt.Sprintf("%d:%02d", t/60, t%60)
}

// canCarryOn: this TV could host the party it's in if the host disappeared.
func (s *Server) canCarryOn(v party.View) bool {
	switch v.Kind {
	case "check", "web": // (a streaming app: every TV opens it itself)
		return true
	case "jellyfin":
		return s.Jellyfin.Connected() && strings.TrimSuffix(s.Settings.Get().Jellyfin.Server, "/") == strings.TrimSuffix(v.Server, "/")
	case "live":
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _, err := s.LiveTV.Channel(ctx, v.Source)
		return err == nil
	}
	return false
}

// hostStopViewing: the host TV stopped watching (Back, standby). It keeps serving the
// others; the party ends when nobody is left.
func (s *Server) hostStopViewing() {
	s.pt.mu.Lock()
	h, f := s.pt.host, s.pt.follow
	if h == nil {
		s.pt.mu.Unlock()
		return
	}
	self := s.Peers.Self()
	others := 0
	for _, m := range h.view.Members {
		if m.ID != self {
			others++
		}
	}
	if others == 0 {
		s.pt.mu.Unlock()
		s.endParty("")
		return
	}
	h.view.Members = slices.DeleteFunc(h.view.Members, func(m party.Member) bool { return m.ID == self })
	delete(h.waiting, self)
	h.startPending = false
	s.pt.follow = nil
	noteLocked(h, h.view.HostName+" stopped watching")
	s.publishLocked()
	s.pt.mu.Unlock()
	if f != nil {
		f.cancel()
		s.restoreSwitches(f)
	}
	go s.announceNow("")
	s.Log.Info("host stopped watching; still serving the party")
}

// rejoinOwn: the host TV watches its party again.
func (s *Server) rejoinOwn() error {
	s.pt.mu.Lock()
	h := s.pt.host
	if h == nil {
		s.pt.mu.Unlock()
		return errors.New("that party has ended")
	}
	if s.pt.follow != nil {
		s.pt.mu.Unlock()
		return nil
	}
	st := s.Settings.Get()
	delay, auto := s.soundDelay()
	h.view.Members = append(h.view.Members, party.Member{ID: s.Peers.Self(), Name: st.TVName, Host: true, Video: true, Sound: true,
		Volume: 100, Delay: delay, DelayAuto: auto, CanHost: true})
	noteLocked(h, st.TVName+" is watching again")
	v := h.snapshot()
	s.publishLocked()
	s.pt.mu.Unlock()
	return s.followParty(v, "", "")
}

// endIfEmptyLocked: nobody is watching any more (the host only serving): end it. Returns
// true when the caller must call endParty (outside the lock).
func endIfEmptyLocked(h *hostParty) bool { return h != nil && len(h.view.Members) == 0 }

// partyEnd: end the party for everyone (any TV, phone or browser).
func (s *Server) partyEnd(w http.ResponseWriter, r *http.Request) {
	s.pt.mu.Lock()
	hosting := s.pt.host != nil
	s.pt.mu.Unlock()
	if hosting {
		s.endParty("")
		ok(w)
		return
	}
	if err := s.forwardToHost(r.Context(), "/api/party/end", map[string]any{}); err != nil {
		jsonErr(w, http.StatusConflict, err.Error())
		return
	}
	ok(w)
}

// setTracks: the soundtracks and subtitles of the party's video, read from the host's
// player once it has opened it (for each TV's language choice).
func (s *Server) loadTracks() {
	var list []struct {
		ID       int    `json:"id"`
		Type     string `json:"type"`
		Lang     string `json:"lang"`
		Title    string `json:"title"`
		Codec    string `json:"codec"`
		External bool   `json:"external"`
	}
	if err := s.playerGet("track-list", &list); err != nil {
		return
	}
	var tracks []party.Track
	for _, t := range list {
		if t.Type == "audio" || t.Type == "sub" && !t.External {
			tracks = append(tracks, party.Track{ID: t.ID, Type: t.Type, Lang: t.Lang, Title: t.Title, Codec: t.Codec})
		}
	}
	s.pt.mu.Lock()
	if h := s.pt.host; h != nil {
		h.view.Tracks = tracks
		s.publishLocked()
	}
	s.pt.mu.Unlock()
}

// overlayMessage: what the player's overlay asks (its Watch together menu, and pause /
// play / seek while watching together).
func (s *Server) overlayMessage(args []string) {
	if len(args) == 0 {
		return
	}
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	num := func(i int) int { n, _ := strconv.Atoi(arg(i)); return n }
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var err error
	switch args[0] {
	case "party-start":
		_, err = s.hostParty()
	case "party-add":
		err = s.addTV(ctx, arg(1))
	case "party-join":
		err = s.joinParty(arg(1))
	case "party-leave":
		s.leaveParty()
	case "party-end":
		s.pt.mu.Lock()
		hosting := s.pt.host != nil
		s.pt.mu.Unlock()
		if hosting {
			s.endParty("")
		} else {
			err = s.forwardToHost(ctx, "/api/party/end", map[string]any{})
		}
	case "party-soundcheck":
		_, err = s.soundCheck(nil)
	case "party-switch": // member field value
		body := map[string]any{"member": arg(1)}
		switch arg(2) {
		case "video", "sound":
			body[arg(2)] = arg(3) == "on"
		case "volume", "audio", "sub", "delay":
			body[arg(2)] = num(3)
		case "delayAuto":
			body["delayAuto"] = true
		case "sleep":
			if arg(3) == "end" {
				body["sleepEnd"] = true
			} else {
				body["sleep"] = num(3)
			}
		}
		err = s.switchMember(ctx, body)
	case "party-next": // the first thing in the queue, now
		if !s.inParty() {
			break
		}
		s.pt.mu.Lock()
		hosting := s.pt.host != nil
		s.pt.mu.Unlock()
		if hosting {
			s.advance(s.Settings.Get().TVName + " skipped ahead")
		} else if v, _ := s.partyView(); len(v.Queue) > 0 {
			err = s.forwardToHost(ctx, "/api/party/queue", map[string]any{"action": "next", "entry": v.Queue[0].Entry, "by": s.Settings.Get().TVName})
		}
	case "party-move": // id: carry on in that room (it joins, this TV leaves once it's in step)
		err = s.moveTo(ctx, arg(1))
	case "sleep": // minutes | end | off: this TV's sleep timer
		switch arg(1) {
		case "end":
			s.SetSleep(0, true)
		case "off":
			s.SetSleep(0, false)
		default:
			s.SetSleep(num(1), false)
		}
	case "party-track": // kind id: this TV's own choice in the overlay's lists
		field := "audio"
		if arg(1) == "sub" {
			field = "sub"
		}
		err = s.switchMember(ctx, map[string]any{"member": s.Peers.Self(), field: num(2)})
	default:
		if s.inParty() {
			s.partyAsk(args)
		} else if s.inGroup() {
			s.togetherAsk(args)
		}
	}
	if err != nil {
		s.toast("Watch together", err.Error())
	}
}

// overlayInfo is what the player's overlay shows in its Watch together menu.
type overlayInfo struct {
	party.View
	Me      string    `json:"me"`
	Joining bool      `json:"joining"`
	TVs     []peerRef `json:"tvs"` // linked TVs not in the party
}

type peerRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (s *Server) linkedNotIn(v *party.View) []peerRef {
	out := []peerRef{}
	for _, p := range s.Peers.List() {
		if v != nil && slices.ContainsFunc(v.Members, func(m party.Member) bool { return m.ID == p.ID }) {
			continue
		}
		out = append(out, peerRef{p.ID, p.Name})
	}
	return out
}

// pushOverlay sends the party to this TV's player overlay when it changed.
func (s *Server) pushOverlay(f *follower, v party.View) {
	v.Stream = ""
	b, _ := json.Marshal(overlayInfo{View: v, Me: s.Peers.Self(), Joining: !f.synced, TVs: s.linkedNotIn(&v)})
	if string(b) == f.pushed {
		return
	}
	f.pushed = string(b)
	_ = s.Player.Command("script-message", "hearth-party", string(b))
}

// partyAdd: bring another TV in (it wakes and joins); starts the party if there's none.
func (s *Server) partyAdd(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.addTV(r.Context(), req.ID); err != nil {
		jsonErr(w, http.StatusConflict, err.Error())
		return
	}
	ok(w)
}

func (s *Server) addTV(ctx context.Context, id string) error {
	v, in := s.partyView()
	if !in {
		if _, err := s.hostParty(); err != nil {
			return err
		}
		v, _ = s.partyView()
	}
	if v.HostID != s.Peers.Self() { // a member asks the host to do it
		return s.forwardToHost(ctx, "/api/party/add", idReq{ID: id})
	}
	p, found := s.Peers.Get(id)
	if !found {
		return errors.New("That TV isn't linked")
	}
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if _, err := s.Peers.Call(c, p.URL, p.Token, "POST", "/api/party/invite", map[string]string{"host": s.Peers.Self()}, nil); err != nil {
		return errors.New(p.Name + ": " + err.Error())
	}
	return nil
}

// switchReq: a TV's switches, as any TV, phone or browser sets them.
type switchReq struct {
	Member string `json:"member"`
	Video  *bool  `json:"video,omitempty"`
	Sound  *bool  `json:"sound,omitempty"`
	Volume *int   `json:"volume,omitempty"`
	Audio  *int   `json:"audio,omitempty"` // soundtrack (0 = usual)
	Sub    *int   `json:"sub,omitempty"`   // subtitles (0 = usual, -1 = off)
	// Sound delay (ms) of that TV, or back to what the TV reports (delayAuto).
	Delay     *int `json:"delay,omitempty"`
	DelayAuto bool `json:"delayAuto,omitempty"`
	// Sleep timer of that TV: minutes (0 = off), or at the end of the video.
	Sleep    *int `json:"sleep,omitempty"`
	SleepEnd bool `json:"sleepEnd,omitempty"`
}

// partySwitch: a TV's Video / Sound / volume / language / sound delay.
func (s *Server) partySwitch(w http.ResponseWriter, r *http.Request) {
	var req map[string]any
	if !readJSON(w, r, &req) {
		return
	}
	if fr, ok := friendFrom(r); ok { // a friend's TV changes only its own picture, sound and language
		if m, _ := req["member"].(string); m != fr.ID {
			jsonErr(w, http.StatusForbidden, "Friends can change only their own TV")
			return
		}
		for _, k := range []string{"delay", "delayAuto", "sleep", "sleepEnd"} {
			delete(req, k)
		}
	}
	if err := s.switchMember(r.Context(), req); err != nil {
		jsonErr(w, http.StatusConflict, err.Error())
		return
	}
	ok(w)
}

func (s *Server) switchMember(ctx context.Context, body map[string]any) error {
	b, _ := json.Marshal(body)
	var req switchReq
	if err := json.Unmarshal(b, &req); err != nil {
		return err
	}
	if req.Sleep != nil || req.SleepEnd { // each TV keeps its own timer: tell that TV
		minutes := 0
		if req.Sleep != nil {
			minutes = *req.Sleep
		}
		if err := s.setMemberSleep(ctx, req.Member, sleepReq{Minutes: minutes, End: req.SleepEnd}); err != nil {
			return err
		}
		if req.Video == nil && req.Sound == nil && req.Volume == nil && req.Audio == nil && req.Sub == nil && req.Delay == nil && !req.DelayAuto {
			return nil
		}
		req.Sleep, req.SleepEnd = nil, false
	}
	if req.Delay != nil || req.DelayAuto { // each TV keeps its own delay: tell that TV
		if err := s.setMemberDelay(ctx, req.Member, req.Delay, req.DelayAuto); err != nil {
			return err
		}
		if req.Video == nil && req.Sound == nil && req.Volume == nil && req.Audio == nil && req.Sub == nil {
			return nil
		}
		req.Delay, req.DelayAuto = nil, false
	}
	s.pt.mu.Lock()
	h := s.pt.host
	if h == nil {
		s.pt.mu.Unlock()
		return s.forwardToHost(ctx, "/api/party/switch", req)
	}
	found := false
	for i := range h.view.Members {
		m := &h.view.Members[i]
		if m.ID != req.Member {
			continue
		}
		found = true
		if req.Video != nil {
			m.Video = *req.Video
		}
		if req.Sound != nil {
			m.Sound = *req.Sound
		}
		if req.Volume != nil {
			m.Volume = max(0, min(100, *req.Volume))
		}
		if req.Audio != nil {
			m.Audio = max(0, *req.Audio)
		}
		if req.Sub != nil {
			m.Sub = max(-1, *req.Sub)
		}
	}
	if found {
		s.publishLocked()
	}
	s.pt.mu.Unlock()
	if !found {
		return errors.New("That TV isn't in the party")
	}
	return nil
}

// partySoundCheck: every TV (or the ones listed) plays the same clicks in step, to line up
// their sound delays by ear.
func (s *Server) partySoundCheck(w http.ResponseWriter, r *http.Request) {
	var req struct{ TVs []string }
	if !readJSON(w, r, &req) {
		return
	}
	v, failed, err := s.soundCheckFor(req.TVs)
	if err != nil {
		jsonErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, map[string]any{"party": v.ID, "notReached": failed})
}

func (s *Server) soundCheck(ids []string) (party.View, error) {
	v, failed, err := s.soundCheckFor(ids)
	if err == nil && len(failed) > 0 {
		s.toast("Sound check", "Couldn't reach "+strings.Join(failed, ", "))
	}
	return v, err
}

func (s *Server) soundCheckFor(ids []string) (party.View, []string, error) {
	if _, in := s.partyView(); in {
		s.endParty("")
	}
	v, err := s.hostWith(partySource{Kind: "check", ID: "check", Title: "Sound check"}, 0)
	if err != nil {
		return v, nil, err
	}
	if len(ids) == 0 {
		for _, p := range s.Peers.List() {
			ids = append(ids, p.ID)
		}
	}
	var mu sync.Mutex
	failed := []string{}
	var wg sync.WaitGroup
	for _, id := range ids {
		p, ok := s.Peers.Get(id)
		if !ok {
			continue
		}
		wg.Add(1)
		go func(p peers.Peer) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if _, err := s.Peers.Call(ctx, p.URL, p.Token, "POST", "/api/party/invite", map[string]string{"host": s.Peers.Self()}, nil); err != nil {
				mu.Lock()
				failed = append(failed, p.Name)
				mu.Unlock()
			}
		}(p)
	}
	wg.Wait()
	return v, failed, nil
}

// DecorateExtras tells the player's overlay about the linked TVs (its Watch together
// menu), and whether what's starting (title) can be watched together.
func (s *Server) DecorateExtras(title string, e *player.Extras) {
	for _, p := range s.Peers.List() {
		e.Peers = append(e.Peers, player.Peer{ID: p.ID, Name: p.Name})
	}
	s.pt.mu.Lock()
	e.PartyOK = s.pt.now != nil && s.pt.now.Title == title
	s.pt.mu.Unlock()
	e.SleepAt, e.SleepEnd = s.SleepInfo()
}

// OverlayMessage: requests from the player's overlay.
func (s *Server) OverlayMessage(args []string) { s.overlayMessage(args) }

// --- phones as headphones ---
//
// A phone in the party plays the sound itself, in step with every TV: it asks its TV for
// the party's clock (/api/party/now, to line its own clock up) and for the sound from a
// moment on (/api/party/listen), as plain 48 kHz stereo where the time of every sample is
// known, then plays each sample at the moment the party reaches it.

// partyNow: the host's clock and the party (for a phone to line up with).
func (s *Server) partyNow(w http.ResponseWriter, r *http.Request) {
	s.pt.mu.Lock()
	f := s.pt.follow
	hosting := s.pt.host != nil
	s.pt.mu.Unlock()
	off := time.Duration(0)
	if f != nil && !hosting {
		f.mu.Lock()
		off = f.offset
		f.mu.Unlock()
	} else if f == nil && !hosting {
		jsonErr(w, http.StatusConflict, "Not watching together")
		return
	}
	v, _ := s.partyView()
	v.Stream = ""
	writeJSON(w, map[string]any{"t": time.Now().Add(off).UnixNano(), "party": v})
}

// partyListen streams the party's sound from a moment on: 8 bytes (the moment of the first
// sample, seconds, float64 little-endian), then signed 16-bit 48 kHz stereo.
func (s *Server) partyListen(w http.ResponseWriter, r *http.Request) {
	v, in := s.partyView()
	if !in {
		jsonErr(w, http.StatusConflict, "Not watching together")
		return
	}
	s.pt.mu.Lock()
	base := "http://127.0.0.1:" + s.Port
	if f := s.pt.follow; f != nil && f.base != "" {
		base = f.base
	}
	s.pt.mu.Unlock()
	from, _ := strconv.ParseFloat(r.URL.Query().Get("from"), 64)
	track, _ := strconv.Atoi(r.URL.Query().Get("track")) // the player's soundtrack number
	// In real time after a 3 s head start: the phone keeps a little ahead, never the film.
	args := []string{"-hide_banner", "-nostdin", "-readrate", "1", "-readrate_initial_burst", "3"}
	if v.Live {
		// A live channel: the sound from now on, with the broadcast's own clock (the same one
		// the TVs line up on); the first sample's moment comes from ffmpeg's report.
		args = append(args, "-loglevel", "info", "-copyts", "-i", base+v.Stream, "-af", "ashowinfo")
	} else {
		args = append(args, "-loglevel", "error", "-ss", strconv.FormatFloat(max(0, from), 'f', 3, 64), "-i", base+v.Stream)
	}
	sel := "0:a:0"
	if track > 0 {
		sel = "0:a:" + strconv.Itoa(track-1)
	}
	args = append(args, "-map", sel, "-vn", "-sn", "-ac", "2", "-ar", "48000", "-f", "s16le", "-")
	cmd := exec.CommandContext(r.Context(), "ffmpeg", args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		jsonErr(w, http.StatusServiceUnavailable, "Can't make the sound for phones: "+err.Error())
		return
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	start := max(0, from)
	if v.Live {
		first := make(chan float64, 1)
		go func() { // find the first sample's moment, then keep draining the report
			sc := bufio.NewScanner(stderr)
			found := false
			for sc.Scan() {
				if found {
					continue
				}
				if _, rest, ok := strings.Cut(sc.Text(), "pts_time:"); ok {
					if f, err := strconv.ParseFloat(strings.Fields(rest)[0], 64); err == nil {
						first <- f
						found = true
					}
				}
			}
		}()
		select {
		case start = <-first:
		case <-time.After(15 * time.Second):
			jsonErr(w, http.StatusGatewayTimeout, "The channel didn't send any sound")
			return
		case <-r.Context().Done():
			return
		}
	} else {
		go func() { _, _ = io.Copy(io.Discard, stderr) }()
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	head := make([]byte, 8)
	binary.LittleEndian.PutUint64(head, math.Float64bits(start))
	if _, err := w.Write(head); err != nil {
		return
	}
	fl, _ := w.(http.Flusher)
	buf := make([]byte, 48000*4/25) // 40 ms
	for {
		n, err := io.ReadFull(out, buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

// reportInStep: this TV has caught up with everyone (a room switch waits for it).
func (s *Server) reportInStep(f *follower) {
	if f.base == "" {
		s.pt.mu.Lock()
		if h := s.pt.host; h != nil {
			for i := range h.view.Members {
				if h.view.Members[i].ID == s.Peers.Self() {
					h.view.Members[i].InStep = true
				}
			}
			s.publishLocked()
		}
		s.pt.mu.Unlock()
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, _ = s.Peers.Call(ctx, f.base, f.token, "POST", "/api/party/report", map[string]any{"member": s.Peers.Self(), "inStep": true}, nil)
	}()
}

// --- room switch ---

// partyMove: carry on in another room without a gap (from the phone or the player's menu).
func (s *Server) partyMove(w http.ResponseWriter, r *http.Request) {
	var req struct{ To string }
	if !readJSON(w, r, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	if err := s.moveTo(ctx, req.To); err != nil {
		jsonErr(w, http.StatusConflict, err.Error())
		return
	}
	ok(w)
}

// canMoveSeamlessly: what's playing here can be carried to another room in step.
func (s *Server) canMoveSeamlessly() bool {
	if s.inParty() {
		return true
	}
	s.pt.mu.Lock()
	src := s.pt.now
	s.pt.mu.Unlock()
	n, playing := s.Player.Now()
	return src != nil && playing && n.Title == src.Title
}

// moveTo: the other TV joins (starting a party if needed), and once it's in step this TV
// fades out and leaves. The house never stops playing.
func (s *Server) moveTo(ctx context.Context, to string) error {
	p, ok := s.Peers.Get(to)
	if !ok {
		return errNotLinked
	}
	if !s.canMoveSeamlessly() {
		return errors.New("Only Jellyfin, your own files and Live TV can move without a gap")
	}
	v, in := s.partyView()
	member := in && slices.ContainsFunc(v.Members, func(m party.Member) bool { return m.ID == to })
	if !member {
		if err := s.addTV(ctx, to); err != nil {
			return err
		}
	}
	for {
		v, in := s.partyView()
		if !in {
			return errors.New("Watch together stopped")
		}
		for _, m := range v.Members {
			if m.ID == to && m.InStep {
				s.notice("Carrying on in "+p.Name, "")
				s.fadeOut(1500 * time.Millisecond)
				s.leaveParty()
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return errors.New(p.Name + " didn't catch up in time; both keep playing")
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// --- subtitles on phones ---

var textSubs = map[string]bool{"subrip": true, "srt": true, "ass": true, "ssa": true, "webvtt": true, "mov_text": true, "text": true}

// partySubs: one subtitle track of the party's video as WebVTT, for a phone to show in
// step (text subtitles only; picture ones stay on the TV).
func (s *Server) partySubs(w http.ResponseWriter, r *http.Request) {
	v, in := s.partyView()
	if !in || v.Live {
		jsonErr(w, http.StatusConflict, "No subtitles to show")
		return
	}
	track, _ := strconv.Atoi(r.URL.Query().Get("track"))
	idx := 0
	for _, t := range v.Tracks {
		if t.Type != "sub" {
			continue
		}
		idx++
		if t.ID == track {
			if !textSubs[t.Codec] {
				jsonErr(w, http.StatusConflict, "Those subtitles are pictures; they can only show on the TV")
				return
			}
			break
		}
	}
	key := v.ID + "/" + strconv.Itoa(v.Seq) + "/" + strconv.Itoa(track)
	s.pt.mu.Lock()
	cached, have := s.pt.subs[key]
	base := "http://127.0.0.1:" + s.Port
	if f := s.pt.follow; f != nil && f.base != "" {
		base = f.base
	}
	s.pt.mu.Unlock()
	if !have {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
		defer cancel()
		out, err := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-nostdin", "-loglevel", "error",
			"-i", base+v.Stream, "-map", "0:s:"+strconv.Itoa(max(0, idx-1)), "-f", "webvtt", "-").Output()
		if err != nil {
			jsonErr(w, http.StatusBadGateway, "Couldn't read the subtitles")
			return
		}
		cached = out
		s.pt.mu.Lock()
		if s.pt.subs == nil {
			s.pt.subs = map[string][]byte{}
		}
		s.pt.subs[key] = out
		s.pt.mu.Unlock()
	}
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	_, _ = w.Write(cached)
}

// --- music in every room ---

// partyMusic: everything this TV plays (Spotify, AirPlay, Jellyfin music…) plays on the
// other TVs (and phones) too, in step.
func (s *Server) partyMusic(w http.ResponseWriter, r *http.Request) {
	var req struct{ TVs []string }
	if !readJSON(w, r, &req) {
		return
	}
	if _, in := s.partyView(); in {
		s.endParty("")
	}
	v, err := s.hostWith(partySource{Kind: "room", ID: "room", Title: s.Settings.Get().TVName + "'s music"}, 0)
	if err != nil {
		jsonErr(w, http.StatusConflict, err.Error())
		return
	}
	ids := req.TVs
	if len(ids) == 0 {
		for _, p := range s.Peers.List() {
			ids = append(ids, p.ID)
		}
	}
	failed := s.inviteAll(ids)
	writeJSON(w, map[string]any{"party": v.ID, "notReached": failed})
}

// inviteAll asks these TVs to join the party we host; returns the ones that didn't answer.
func (s *Server) inviteAll(ids []string) []string {
	var mu sync.Mutex
	failed := []string{}
	var wg sync.WaitGroup
	for _, id := range ids {
		p, ok := s.Peers.Get(id)
		if !ok {
			continue
		}
		wg.Add(1)
		go func(p peers.Peer) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if _, err := s.Peers.Call(ctx, p.URL, p.Token, "POST", "/api/party/invite", map[string]string{"host": s.Peers.Self()}, nil); err != nil {
				mu.Lock()
				failed = append(failed, p.Name)
				mu.Unlock()
			}
		}(p)
	}
	wg.Wait()
	return failed
}

// startRoomSound captures everything this TV plays and relays it, encoded, to the party.
// Everything that makes sound goes to a silent virtual output whose sound is captured; the
// host's own player plays the relay on the real output (realSink), like every other TV.
func (s *Server) startRoomSound(h *hostParty) (realSink string, err error) {
	var input []string
	cleanup := func() {}
	if s.Dev || os.Getenv("HEARTH_ROOM_TEST") != "" {
		// Development: a test tone instead of the desktop's own sound.
		input = []string{"-re", "-f", "lavfi", "-i", "sine=frequency=330:sample_rate=48000"}
	} else {
		prev, err := pactl("get-default-sink")
		if err != nil {
			return "", err
		}
		mod, err := pactl("load-module", "module-null-sink", "sink_name="+roomSink,
			"sink_properties=device.description=Watch-together", "rate=48000", "channels=2")
		if err != nil {
			return "", err
		}
		_, _ = pactl("set-default-sink", roomSink)
		moveAll(roomSink)
		realSink = prev
		input = []string{"-f", "pulse", "-i", roomSink + ".monitor"}
		cleanup = func() {
			_, _ = pactl("set-default-sink", prev)
			moveAll(prev)
			_, _ = pactl("unload-module", mod)
		}
	}
	args := append([]string{"-hide_banner", "-nostdin", "-loglevel", "error"}, input...)
	args = append(args, "-ac", "2", "-ar", "48000", "-c:a", "aac", "-b:a", "256k", "-f", "mpegts", "-flush_packets", "1", "-")
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		cleanup()
		return "", err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		cleanup()
		return "", err
	}
	h.relay = party.NewRelayFrom(func() {
		cancel()
		_ = cmd.Wait()
		cleanup()
	})
	h.relay.StartFrom(out, cancel)
	return realSink, nil
}

const roomSink = "hearth_room"

// --- video wall ---

// partyWall: the TVs side by side (or in a square) show one big picture, each its tile.
// {cols, rows} with tiles in the order given (default: as they joined); {cols: 0}: off.
func (s *Server) partyWall(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Cols  int      `json:"cols"`
		Rows  int      `json:"rows"`
		Order []string `json:"order,omitempty"` // member ids, left to right then top to bottom
	}
	if !readJSON(w, r, &req) {
		return
	}
	s.pt.mu.Lock()
	h := s.pt.host
	if h == nil {
		s.pt.mu.Unlock()
		if err := s.forwardToHost(r.Context(), "/api/party/wall", req); err != nil {
			jsonErr(w, http.StatusConflict, err.Error())
			return
		}
		ok(w)
		return
	}
	cols, rows := max(0, min(4, req.Cols)), max(0, min(4, req.Rows))
	if cols*rows < 2 {
		cols, rows = 0, 0
	}
	h.view.WallCols, h.view.WallRows = cols, rows
	order := req.Order
	for _, m := range h.view.Members { // everyone not listed, in joining order
		if !slices.Contains(order, m.ID) {
			order = append(order, m.ID)
		}
	}
	for i := range h.view.Members {
		m := &h.view.Members[i]
		m.WallCol, m.WallRow = 0, 0
		if cols > 0 {
			if n := slices.Index(order, m.ID); n >= 0 && n < cols*rows {
				m.WallCol, m.WallRow = n%cols, n/cols
			}
		}
	}
	if cols > 0 {
		noteLocked(h, fmt.Sprintf("Video wall %d×%d", cols, rows))
	} else {
		noteLocked(h, "Video wall off")
	}
	s.publishLocked()
	s.pt.mu.Unlock()
	ok(w)
}

// --- streaming apps (Netflix, Hulu, YouTube…) ---

// webStep: the page keeps itself in step; here only the screen switch, and leaving when
// the app was closed (Back to Home) for a while.
func (s *Server) webStep(f *follower, v party.View) bool {
	var me party.Member
	for _, m := range v.Members {
		if m.ID == s.Peers.Self() {
			me = m
		}
	}
	f.mu.Lock()
	was := f.switch_
	f.switch_ = me
	seen := f.webSeen
	f.mu.Unlock()
	if me.ID != "" && was.ID != "" && me.Video != was.Video {
		_ = s.Launcher.Screen(me.Video)
	}
	if !seen.IsZero() && time.Since(seen) > 15*time.Second && os.Getenv("HEARTH_WEB_TEST") == "" &&
		s.Launcher.Foreground() != v.Source {
		go s.leaveParty() // the app was closed on this TV
		return false
	}
	return true
}

// partyWeb: a streaming page in a party reports its video and gets the timeline back, in
// this TV's clock (ms), with this TV's sound delay, volume and mute.
func (s *Server) partyWeb(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Position *float64 `json:"position"`
		Paused   bool     `json:"paused"`
		Waiting  bool     `json:"waiting"`
		Ad       bool     `json:"ad"`
		Actions  []struct {
			Action string  `json:"action"`
			Pos    float64 `json:"pos"`
		} `json:"actions"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	s.pt.mu.Lock()
	f, h := s.pt.follow, s.pt.host
	s.pt.mu.Unlock()
	if f == nil {
		writeJSON(w, map[string]bool{"active": false})
		return
	}
	f.mu.Lock()
	v, off := f.view, f.offset
	f.webSeen = time.Now()
	adWas := f.webAd
	f.webAd = req.Ad
	f.mu.Unlock()
	if v.Kind != "web" {
		writeJSON(w, map[string]bool{"active": false})
		return
	}
	// The host's own page starts the party's clock where it is.
	if h != nil && req.Position != nil && !req.Waiting {
		s.pt.mu.Lock()
		if h.startPending {
			h.startPending = false
			h.view.State = party.State{Playing: !req.Paused, Pos: *req.Position, At: hostNow()}
			s.publishLocked()
			v = h.view
		}
		s.pt.mu.Unlock()
	}
	if req.Ad != adWas { // an ad: the others wait for this TV
		pos := 0.0
		if req.Position != nil {
			pos = *req.Position
		}
		s.report(f, req.Ad, pos)
	}
	for _, a := range req.Actions {
		go func(action string, pos float64) { _ = s.partyControl(action, pos) }(a.Action, a.Pos)
	}
	var me party.Member
	for _, m := range v.Members {
		if m.ID == s.Peers.Self() {
			me = m
		}
	}
	writeJSON(w, map[string]any{
		"active": true, "playing": v.State.Playing, "pos": v.State.Pos,
		"at":    float64(v.State.At-off.Nanoseconds()) / 1e6, // ms, this TV's clock
		"delay": me.Delay, "live": v.Live, "volume": me.Volume, "muted": me.ID != "" && !me.Sound,
	})
}

// isHLS: a playlist of segments (internet channels), not one continuous stream.
func isHLS(u string) bool {
	p, err := url.Parse(u)
	return err == nil && strings.HasSuffix(strings.ToLower(p.Path), ".m3u8")
}

// relayHLS reads an HLS channel once (ffmpeg, no re-encoding) and relays it as one stream,
// so every TV in the party gets the same pictures with the same clock.
func (s *Server) relayHLS(h *hostParty, u string, done func()) error {
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-nostdin", "-loglevel", "error",
		"-i", u, "-map", "0", "-c", "copy", "-f", "mpegts", "-")
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return err
	}
	h.relay = party.NewRelayFrom(func() {
		cancel()
		_ = cmd.Wait()
		done()
	})
	h.relay.Backlog = 6 << 20
	h.relay.StartFrom(out, cancel)
	return nil
}
