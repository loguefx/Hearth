package api

// Watch together (Jellyfin SyncPlay): start or join a watch party; everyone's pause, play and
// seek happen at the same moment on every screen in the group, Hearth or Jellyfin's apps.

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"hearth/internal/jellyfin"
)

type together struct {
	mu       sync.Mutex
	active   bool
	group    jellyfin.Group
	item     string // what the group plays
	plItem   string // its playlist entry id (SyncPlay wants it back with "ready")
	loading  bool   // loaded paused, about to tell the group we're ready
	timer    *time.Timer
	clock    jellyfin.Clock
	measured time.Time
}

func (s *Server) inGroup() bool {
	s.tg.mu.Lock()
	defer s.tg.mu.Unlock()
	return s.tg.active
}

// measure refreshes the clock comparison with the server (at most once a minute).
func (s *Server) measure(ctx context.Context) {
	s.tg.mu.Lock()
	fresh := time.Since(s.tg.measured) < time.Minute
	s.tg.mu.Unlock()
	if fresh {
		return
	}
	if err := s.tg.clock.Measure(ctx, s.Jellyfin); err == nil {
		s.tg.mu.Lock()
		s.tg.measured = time.Now()
		s.tg.mu.Unlock()
	}
}

func (s *Server) togetherState(w http.ResponseWriter, r *http.Request) {
	s.tg.mu.Lock()
	out := map[string]any{"active": s.tg.active, "group": s.tg.group}
	s.tg.mu.Unlock()
	if s.Jellyfin.Connected() {
		if g, err := s.Jellyfin.SyncList(r.Context()); err == nil {
			out["groups"] = g
		}
	}
	writeJSON(w, out)
}

// togetherStart: a new watch party, playing itemId (from where this profile left off).
func (s *Server) togetherStart(w http.ResponseWriter, r *http.Request) {
	var req struct{ ItemID string }
	if !readJSON(w, r, &req) {
		return
	}
	ctx := r.Context()
	it, err := s.Jellyfin.Playable(ctx, req.ItemID)
	if err != nil {
		jsonErr(w, http.StatusBadGateway, err.Error())
		return
	}
	s.measure(ctx)
	name := s.Profiles.Current().Name + "'s watch party"
	if err := s.Jellyfin.SyncNew(ctx, name); err != nil {
		jsonErr(w, http.StatusBadGateway, "Couldn't start a watch party: "+err.Error())
		return
	}
	if err := s.Jellyfin.SyncQueue(ctx, it.ID, it.Position()); err != nil {
		jsonErr(w, http.StatusBadGateway, err.Error())
		return
	}
	ok(w)
}

func (s *Server) togetherJoin(w http.ResponseWriter, r *http.Request) {
	var req struct{ GroupID string }
	if !readJSON(w, r, &req) {
		return
	}
	s.measure(r.Context())
	if err := s.Jellyfin.SyncJoin(r.Context(), req.GroupID); err != nil {
		jsonErr(w, http.StatusBadGateway, "Couldn't join: "+err.Error())
		return
	}
	ok(w)
}

func (s *Server) togetherLeave(w http.ResponseWriter, r *http.Request) {
	_ = s.Jellyfin.SyncLeave(r.Context())
	s.leftGroup()
	ok(w)
}

func (s *Server) leftGroup() {
	s.tg.mu.Lock()
	was := s.tg.active
	s.tg.active, s.tg.group, s.tg.item, s.tg.loading = false, jellyfin.Group{}, "", false
	if s.tg.timer != nil {
		s.tg.timer.Stop()
	}
	s.tg.mu.Unlock()
	if was {
		s.Bus.Publish("together", nil)
	}
}

func (s *Server) tellPlayerCount() {
	s.tg.mu.Lock()
	n := len(s.tg.group.Participants)
	s.tg.mu.Unlock()
	_ = s.Player.Command("script-message", "hearth-together", strconv.Itoa(n))
}

// togetherGroup handles the group's news from the server.
func (s *Server) togetherGroup(kind string, data json.RawMessage) {
	switch kind {
	case "GroupJoined":
		var g jellyfin.Group
		_ = json.Unmarshal(data, &g)
		s.tg.mu.Lock()
		s.tg.active, s.tg.group = true, g
		s.tg.mu.Unlock()
		s.notice("Watch party: "+g.Name, "Pause, play and skip happen for everyone.")
		s.Bus.Publish("together", nil)
	case "UserJoined", "UserLeft":
		var who string
		_ = json.Unmarshal(data, &who)
		s.tg.mu.Lock()
		if kind == "UserJoined" {
			s.tg.group.Participants = append(s.tg.group.Participants, who)
		} else {
			for i, p := range s.tg.group.Participants {
				if p == who {
					s.tg.group.Participants = append(s.tg.group.Participants[:i], s.tg.group.Participants[i+1:]...)
					break
				}
			}
		}
		s.tg.mu.Unlock()
		verb := map[string]string{"UserJoined": " joined", "UserLeft": " left"}[kind]
		s.notice(who+verb+" the watch party", "")
		s.tellPlayerCount()
		s.Bus.Publish("together", nil)
	case "GroupLeft", "NotInGroup", "GroupDoesNotExist":
		if s.inGroup() {
			s.notice("Left the watch party", "")
		}
		s.leftGroup()
	case "PlayQueue":
		var q struct {
			Playlist []struct {
				ItemID         string `json:"ItemId"`
				PlaylistItemID string `json:"PlaylistItemId"`
			} `json:"Playlist"`
			Index int   `json:"PlayingItemIndex"`
			Start int64 `json:"StartPositionTicks"`
		}
		if json.Unmarshal(data, &q) != nil || q.Index < 0 || q.Index >= len(q.Playlist) {
			return
		}
		p := q.Playlist[q.Index]
		start := float64(q.Start) / 1e7
		s.tg.mu.Lock()
		same := s.tg.item == p.ItemID && s.Player.Playing()
		s.tg.active, s.tg.item, s.tg.plItem, s.tg.loading = true, p.ItemID, p.PlaylistItemID, !same
		s.tg.mu.Unlock()
		if same {
			return
		}
		// Load it paused at the group's position, then say we're ready.
		go func() {
			if err := s.playJellyfinAt(p.ItemID, start, true); err != nil {
				s.notice("Couldn't play the watch party's video", err.Error())
				return
			}
			for i := 0; i < 100; i++ { // until mpv has opened the video (≤ 20 s)
				if n, ok := s.Player.Now(); ok && n.Duration > 0 {
					break
				}
				time.Sleep(200 * time.Millisecond)
			}
			s.tellPlayerCount()
			s.ready(start, false)
		}()
	}
}

// ready tells the group this player is loaded at pos.
func (s *Server) ready(pos float64, playing bool) {
	s.tg.mu.Lock()
	pl := s.tg.plItem
	s.tg.loading = false
	s.tg.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.Jellyfin.SyncReady(ctx, true, pl, pos, playing, s.tg.clock.Now())
}

// togetherCommand carries out the server's command at its moment (server time When).
func (s *Server) togetherCommand(cmd string, when time.Time, pos float64, _ string) {
	if !s.inGroup() {
		return
	}
	at := s.tg.clock.Local(when)
	run := func() {
		late := time.Since(at).Seconds() // >0 if the moment has already passed
		switch cmd {
		case "Unpause":
			target := pos + math.Max(0, late)
			if n, ok := s.Player.Now(); ok && math.Abs(n.Position-target) > 0.4 {
				_ = s.Player.Command("seek", target, "absolute+exact")
			}
			_ = s.Player.Command("set_property", "pause", false)
		case "Pause":
			_ = s.Player.Command("set_property", "pause", true)
			_ = s.Player.Command("seek", pos, "absolute+exact")
		case "Seek":
			_ = s.Player.Command("set_property", "pause", true)
			_ = s.Player.Command("seek", pos, "absolute+exact")
			time.Sleep(400 * time.Millisecond) // let it land, then tell the group
			s.ready(pos, false)
		case "Stop":
			s.Player.Stop()
		}
	}
	s.tg.mu.Lock()
	if s.tg.timer != nil {
		s.tg.timer.Stop()
	}
	if d := time.Until(at); d > 0 {
		s.tg.timer = time.AfterFunc(d, run)
		s.tg.mu.Unlock()
		return
	}
	s.tg.mu.Unlock()
	run()
}

// togetherAsk: the viewer pressed pause / play or seeked (overlay, phone, TV remote) while
// in a group: ask the group instead of doing it here.
func (s *Server) togetherAsk(args []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	switch args[0] {
	case "pause":
		_ = s.Jellyfin.SyncPause(ctx)
	case "unpause":
		_ = s.Jellyfin.SyncUnpause(ctx)
	case "seek":
		if len(args) > 1 {
			if pos, err := strconv.ParseFloat(args[1], 64); err == nil {
				_ = s.Jellyfin.SyncSeek(ctx, max(0, pos))
			}
		}
	}
}
