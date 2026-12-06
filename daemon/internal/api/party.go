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
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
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
	Kind    string // jellyfin | local | live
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
	synced  bool // reached the timeline once (from then on, buffering pauses the group)
	count   int  // TVs in the party, as last shown on the player's overlay
	settle  bool // corrected something: fine-tune until within a millisecond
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
	v, err := s.hostParty()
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
		return party.View{}, errors.New("Watch together starts from something playing in Jellyfin, your own files or Live TV")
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
			Kind: src.Kind, Title: src.Title, Artwork: src.Artwork, Live: src.Kind == "live",
			State:   party.State{Pos: pos, At: hostNow()},
			Members: []party.Member{{ID: s.Peers.Self(), Name: st.TVName, Host: true, Video: true, Sound: true, Volume: 100, Delay: delay, DelayAuto: auto}},
		},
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
		h.relay = party.NewRelay(u, done)
		if err := h.relay.Start(); err != nil {
			done()
			return party.View{}, err
		}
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
	case "live":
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
			Delay: max(0, min(500, delay)), DelayAuto: r.URL.Query().Get("auto") == "1"})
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
	h.view.Members = slices.DeleteFunc(h.view.Members, func(m party.Member) bool { return m.ID == id && !m.Host })
	s.setWaitingLocked(id, false, 0)
	s.publishLocked()
	go s.announceNow("")
}

// --- the timeline (host) ---

// control moves the timeline. pt.mu held.
func (s *Server) controlLocked(action string, pos float64) {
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
		}
		h.autoPaused = false
	case "unpause", "play":
		if !st.Playing && !h.startPending {
			h.view.State = party.State{Playing: true, Pos: st.Pos, At: now.Add(300 * time.Millisecond).UnixNano()}
		}
		h.autoPaused = false
	case "toggle":
		if st.Playing {
			s.controlLocked("pause", 0)
		} else {
			s.controlLocked("play", 0)
		}
		return
	case "seek":
		h.view.State = party.State{Playing: st.Playing, Pos: max(0, pos), At: now.Add(500 * time.Millisecond).UnixNano()}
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
	}
	if !readJSON(w, r, &req) {
		return
	}
	s.pt.mu.Lock()
	if h := s.pt.host; h != nil && req.Delay != nil {
		for i := range h.view.Members {
			if h.view.Members[i].ID == req.Member {
				h.view.Members[i].Delay, h.view.Members[i].DelayAuto = *req.Delay, req.DelayAuto
			}
		}
		s.publishLocked()
	} else if h := s.pt.host; h != nil && req.Left && req.Member != h.view.HostID {
		h.view.Members = slices.DeleteFunc(h.view.Members, func(m party.Member) bool { return m.ID == req.Member })
		s.setWaitingLocked(req.Member, false, 0)
		s.publishLocked()
		go s.announceNow("")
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
	f := &follower{view: v, base: base, token: token, cancel: cancel, changed: make(chan struct{}, 1)}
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
	f.mu.Lock()
	v, base, off, run := f.view, f.base, f.offset, f.run
	f.mu.Unlock()
	if base == "" {
		base = "http://127.0.0.1:" + s.Port
	}
	opts := []string{"--cache=yes"}
	start := 0.0
	if v.Live {
		opts = append(opts, "--rebase-start-time=no") // every TV sees the broadcast's own clock
	} else {
		start = v.State.Expected(time.Now().Add(off))
		if v.State.Playing {
			start += party.SeekLead
		}
	}
	host := v.HostID == s.Peers.Self()
	h := s.hostSource()
	s.wakeTV()
	return s.Player.Play(player.Request{
		URL: base + v.Stream, Title: v.Title, Artwork: v.Artwork, Live: v.Live,
		Start: start, Paused: true, Options: opts,
		Extras:    &player.Extras{Together: true},
		OnMessage: s.partyAsk,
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
			current := s.pt.follow != nil && s.pt.follow.run == run
			s.pt.mu.Unlock()
			if current { // Back / Stop on this TV: host ends the party, a member leaves it
				if host {
					s.endParty("")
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
	if !s.Player.Playing() {
		return true // opening
	}
	s.applySwitches(f, v)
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
	paused := s.mpvBool("pause")
	buffering := s.mpvBool("paused-for-cache") || s.mpvBool("seeking")
	if !f.ready && !buffering {
		f.ready = true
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
	if v.State.Playing && st.Wait == 0 && !st.Pause {
		f.synced = true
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
		s.controlLocked(action, pos)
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
	_, err := s.Peers.Call(ctx, f.base, f.token, "POST", "/api/party/control", map[string]any{"action": action, "pos": pos}, nil)
	return err
}

// --- joining another TV's party ---

// joinParty: follow the party a linked TV is hosting.
func (s *Server) joinParty(hostID string) error {
	p, ok := s.Peers.Get(hostID)
	if !ok {
		return errors.New("that TV isn't linked")
	}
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
		} else if time.Since(lost) > 10*time.Second {
			s.partyLost(p)
			return
		}
		time.Sleep(time.Second)
	}
}

func (s *Server) partyLost(host peers.Peer) {
	s.pt.mu.Lock()
	in := s.pt.follow != nil && s.pt.host == nil
	delete(s.pt.nearby, host.ID) // don't offer a party that's gone
	s.pt.mu.Unlock()
	s.Bus.Publish("party-nearby", nil)
	if in {
		s.endParty("Lost " + host.Name + " — Watch together stopped")
		_ = s.Launcher.Home()
	}
}

func (s *Server) leaveParty() {
	s.pt.mu.Lock()
	host := s.pt.host != nil
	s.pt.mu.Unlock()
	if host {
		s.endParty("")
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
	writeJSON(w, out)
}

// partyAdd: bring another TV in (it wakes and joins).
func (s *Server) partyAdd(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !readJSON(w, r, &req) {
		return
	}
	v, in := s.partyView()
	if !in {
		if _, err := s.hostParty(); err != nil {
			jsonErr(w, http.StatusConflict, err.Error())
			return
		}
		v, _ = s.partyView()
	}
	if v.HostID != s.Peers.Self() { // a member asks the host to do it
		if err := s.forwardToHost(r.Context(), "/api/party/add", req); err != nil {
			jsonErr(w, http.StatusBadGateway, err.Error())
			return
		}
		ok(w)
		return
	}
	p, found := s.Peers.Get(req.ID)
	if !found {
		jsonErr(w, http.StatusNotFound, "That TV isn't linked")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if _, err := s.Peers.Call(ctx, p.URL, p.Token, "POST", "/api/party/invite", map[string]string{"host": s.Peers.Self()}, nil); err != nil {
		jsonErr(w, http.StatusBadGateway, p.Name+": "+err.Error())
		return
	}
	ok(w)
}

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
	}
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.partyControl(req.Action, req.Pos); err != nil {
		jsonErr(w, http.StatusConflict, err.Error())
		return
	}
	ok(w)
}

// partySwitch: a TV's Video / Sound / volume (any TV, phone or browser can set any TV's).
func (s *Server) partySwitch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Member string `json:"member"`
		Video  *bool  `json:"video,omitempty"`
		Sound  *bool  `json:"sound,omitempty"`
		Volume *int   `json:"volume,omitempty"`
		// Sound delay (ms) of that TV, or back to what the TV reports (delayAuto).
		Delay     *int `json:"delay,omitempty"`
		DelayAuto bool `json:"delayAuto,omitempty"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.Delay != nil || req.DelayAuto { // each TV keeps its own delay: tell that TV
		if err := s.setMemberDelay(r.Context(), req.Member, req.Delay, req.DelayAuto); err != nil {
			jsonErr(w, http.StatusBadGateway, err.Error())
			return
		}
		if req.Video == nil && req.Sound == nil && req.Volume == nil {
			ok(w)
			return
		}
	}
	s.pt.mu.Lock()
	h := s.pt.host
	if h == nil {
		s.pt.mu.Unlock()
		if err := s.forwardToHost(r.Context(), "/api/party/switch", req); err != nil {
			jsonErr(w, http.StatusConflict, err.Error())
			return
		}
		ok(w)
		return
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
	}
	if found {
		s.publishLocked()
	}
	s.pt.mu.Unlock()
	if !found {
		jsonErr(w, http.StatusNotFound, "That TV isn't in the party")
		return
	}
	ok(w)
}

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
func (s *Server) partySoundCheck(w http.ResponseWriter, r *http.Request) {
	var req struct{ TVs []string }
	if !readJSON(w, r, &req) {
		return
	}
	if _, in := s.partyView(); in {
		s.endParty("")
	}
	v, err := s.hostWith(partySource{Kind: "check", ID: "check", Title: "Sound check"}, 0)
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
	writeJSON(w, map[string]any{"party": v.ID, "notReached": failed})
}
