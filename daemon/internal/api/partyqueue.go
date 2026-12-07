package api

// Watch together: the shared queue (anyone adds what plays next; series carry on with
// their next episode), and parties to pick up later ("Friday night's movie").

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"

	"hearth/internal/config"
	"hearth/internal/party"
)

// --- the queue ---

// partyFind: Jellyfin search for the phone's "Add to the queue" (on the host, which has
// the Jellyfin sign-in the party plays from).
func (s *Server) partyFind(w http.ResponseWriter, r *http.Request) {
	s.pt.mu.Lock()
	hosting := s.pt.host != nil
	f := s.pt.follow
	s.pt.mu.Unlock()
	q := r.URL.Query().Get("q")
	if !hosting && f != nil && f.base != "" {
		var out any
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if _, err := s.Peers.Call(ctx, f.base, f.token, "GET", "/api/party/find?q="+url.QueryEscape(q), nil, &out); err != nil {
			jsonErr(w, http.StatusBadGateway, err.Error())
			return
		}
		writeJSON(w, out)
		return
	}
	if !s.Jellyfin.Connected() {
		jsonErr(w, http.StatusConflict, "The TV that's hosting isn't signed in to Jellyfin")
		return
	}
	items, err := s.Jellyfin.Search(r.Context(), q)
	if err != nil {
		jsonErr(w, http.StatusBadGateway, err.Error())
		return
	}
	out := []party.QueueItem{}
	for _, it := range items {
		c := toCard(it)
		sub := it.Type
		if it.SeriesName != "" {
			sub = fmt.Sprintf("%s · S%d E%d", it.SeriesName, it.SeasonNumber, it.EpisodeNumber)
		} else if it.ProductionYear > 0 {
			sub = fmt.Sprint(it.ProductionYear)
		}
		out = append(out, party.QueueItem{Kind: "jellyfin", Source: it.ID, Title: it.Name, Subtitle: sub, Artwork: cmp.Or(c.Wide, c.Poster, c.Backdrop)})
	}
	writeJSON(w, out)
}

// partyQueue: add / remove / top (play it next) / next (skip to it now).
func (s *Server) partyQueue(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"`
		Source string `json:"source,omitempty"` // add: a Jellyfin item (a series: its next episode)
		Entry  string `json:"entry,omitempty"`
		By     string `json:"by,omitempty"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	s.pt.mu.Lock()
	hosting := s.pt.host != nil
	s.pt.mu.Unlock()
	if !hosting {
		if req.By == "" {
			req.By = s.Settings.Get().TVName
		}
		if err := s.forwardToHost(r.Context(), "/api/party/queue", req); err != nil {
			jsonErr(w, http.StatusConflict, err.Error())
			return
		}
		ok(w)
		return
	}
	by := cmp.Or(req.By, s.Settings.Get().TVName)
	switch req.Action {
	case "add":
		it, err := s.Jellyfin.Playable(r.Context(), req.Source)
		if err != nil {
			jsonErr(w, http.StatusBadGateway, err.Error())
			return
		}
		q := s.queueItem(it.ID, by)
		s.pt.mu.Lock()
		if h := s.pt.host; h != nil {
			h.view.Queue = append(h.view.Queue, q)
			noteLocked(h, by+" added "+q.Title)
			s.publishLocked()
		}
		s.pt.mu.Unlock()
	case "remove", "top":
		s.pt.mu.Lock()
		if h := s.pt.host; h != nil {
			i := slices.IndexFunc(h.view.Queue, func(q party.QueueItem) bool { return q.Entry == req.Entry })
			if i >= 0 {
				q := h.view.Queue[i]
				h.view.Queue = slices.Delete(h.view.Queue, i, i+1)
				if req.Action == "top" {
					h.view.Queue = slices.Insert(h.view.Queue, 0, q)
				}
				s.publishLocked()
			}
		}
		s.pt.mu.Unlock()
	case "next":
		s.pt.mu.Lock()
		if h := s.pt.host; h != nil {
			if i := slices.IndexFunc(h.view.Queue, func(q party.QueueItem) bool { return q.Entry == req.Entry }); i > 0 {
				q := h.view.Queue[i]
				h.view.Queue = slices.Insert(slices.Delete(h.view.Queue, i, i+1), 0, q)
			}
		}
		s.pt.mu.Unlock()
		if !s.advance(by + " skipped ahead") {
			jsonErr(w, http.StatusConflict, "Nothing in the queue")
			return
		}
	default:
		jsonErr(w, http.StatusBadRequest, "unknown action")
		return
	}
	ok(w)
}

// queueItem describes a Jellyfin item for the queue (title, "S1 E3", artwork).
func (s *Server) queueItem(id, by string) party.QueueItem {
	q := party.QueueItem{Entry: randHex(10), Kind: "jellyfin", Source: id, Title: id, By: by}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if it, err := s.Jellyfin.Item(ctx, id); err == nil {
		q.Title = it.Name
		if it.SeriesName != "" {
			q.Title = fmt.Sprintf("%s · S%d E%d · %s", it.SeriesName, it.SeasonNumber, it.EpisodeNumber, it.Name)
		}
		c := toCard(it)
		q.Artwork = cmp.Or(c.Wide, c.Backdrop, c.Poster)
	}
	return q
}

// advance moves the party on to the first thing in the queue. false: the queue is empty.
func (s *Server) advance(why string) bool {
	s.pt.mu.Lock()
	h := s.pt.host
	if h == nil || len(h.view.Queue) == 0 {
		s.pt.mu.Unlock()
		return false
	}
	q := h.view.Queue[0]
	h.view.Queue = h.view.Queue[1:]
	s.pt.mu.Unlock()
	s.changeSource(partySource{Kind: q.Kind, ID: q.Source, Title: q.Title, Artwork: q.Artwork}, 0, why)
	return true
}

// changeSource: the party moves on to another video; every TV reopens it from pos.
func (s *Server) changeSource(src partySource, pos float64, why string) {
	s.pt.mu.Lock()
	defer s.pt.mu.Unlock()
	h := s.pt.host
	if h == nil {
		return
	}
	h.src = src
	v := &h.view
	v.Kind, v.Title, v.Artwork, v.Live = src.Kind, src.Title, src.Artwork, false
	v.Source = src.ID
	v.Seq++
	v.Tracks = nil
	v.State = party.State{Pos: pos, At: hostNow()}
	for i := range v.Members {
		v.Members[i].InStep = false
	}
	h.startPending, h.autoPaused, h.waiting = true, false, map[string]bool{}
	noteLocked(h, why)
	s.publishLocked()
	go s.announceNow("")
	s.Log.Info("watch together: next", "title", src.Title)
}

// hostVideoEnded: the video reached its end on the host. Next in the queue, else a series'
// next episode, else the party is over.
func (s *Server) hostVideoEnded() {
	if s.advance("Up next") {
		return
	}
	s.pt.mu.Lock()
	h := s.pt.host
	var src partySource
	if h != nil {
		src = h.src
	}
	s.pt.mu.Unlock()
	if h != nil && src.Kind == "jellyfin" && !s.sleepWantsStop() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if it, err := s.Jellyfin.Item(ctx, src.ID); err == nil {
			if next, ok := s.Jellyfin.NextEpisode(ctx, it); ok {
				q := s.queueItem(next.ID, "")
				s.changeSource(partySource{Kind: "jellyfin", ID: next.ID, Title: q.Title, Artwork: q.Artwork}, 0, "Next episode")
				return
			}
		}
	}
	s.pt.mu.Lock()
	if s.pt.host != nil {
		s.pt.host.finished = true // (nothing to pick up later)
	}
	s.pt.mu.Unlock()
	s.endParty("")
}

// --- parties to pick up later ---

// savedParty is a party that ended before the film did.
type savedParty struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"` // "Friday night"
	Kind    string            `json:"kind"`
	Source  string            `json:"source"`
	Title   string            `json:"title"`
	Artwork string            `json:"artwork,omitempty"`
	Pos     float64           `json:"pos"`
	Members []party.Member    `json:"members"`
	Queue   []party.QueueItem `json:"queue,omitempty"`
	At      time.Time         `json:"at"`
}

func (s *Server) savedPath() string { return filepath.Join(s.DataDir, "parties.json") }

func (s *Server) savedParties() []savedParty {
	var list []savedParty
	if b, err := os.ReadFile(s.savedPath()); err == nil {
		_ = json.Unmarshal(b, &list)
	}
	list = slices.DeleteFunc(list, func(p savedParty) bool { return time.Since(p.At) > 14*24*time.Hour })
	return list
}

// partyName: "Friday night", "Sunday afternoon".
func partyName(t time.Time) string {
	part := "night"
	switch h := t.Hour(); {
	case h >= 5 && h < 12:
		part = "morning"
	case h >= 12 && h < 17:
		part = "afternoon"
	case h >= 17 && h < 21:
		part = "evening"
	}
	return t.Weekday().String() + " " + part
}

// saveForLater (host, as the party ends): remember it if the film isn't over and more
// than one TV took part.
func (s *Server) saveForLater(h *hostParty, pos float64) {
	if h.finished || h.most < 2 || (h.src.Kind != "jellyfin" && h.src.Kind != "local") || pos < 60 {
		return
	}
	sp := savedParty{ID: h.view.ID, Name: partyName(time.Now()), Kind: h.src.Kind, Source: h.src.ID, Title: h.src.Title,
		Artwork: h.src.Artwork, Pos: pos, Members: h.everyone, Queue: h.view.Queue, At: time.Now()}
	list := append([]savedParty{sp}, s.savedParties()...)
	if len(list) > 5 {
		list = list[:5]
	}
	_ = config.WriteJSON(s.savedPath(), list)
}

// partyResume: pick a saved party up again; the TVs that were in it are asked back.
func (s *Server) partyResume(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !readJSON(w, r, &req) {
		return
	}
	list := s.savedParties()
	i := slices.IndexFunc(list, func(p savedParty) bool { return p.ID == req.ID })
	if i < 0 {
		jsonErr(w, http.StatusNotFound, "That party isn't saved any more")
		return
	}
	sp := list[i]
	if sp.Kind == "local" {
		if _, err := os.Stat(sp.Source); err != nil {
			jsonErr(w, http.StatusConflict, "That file isn't on this TV any more")
			return
		}
	}
	if _, in := s.partyView(); in {
		s.endParty("")
	}
	v, err := s.hostWith(partySource{Kind: sp.Kind, ID: sp.Source, Title: sp.Title, Artwork: sp.Artwork}, sp.Pos)
	if err != nil {
		jsonErr(w, http.StatusConflict, err.Error())
		return
	}
	var ids []string
	s.pt.mu.Lock()
	if h := s.pt.host; h != nil {
		h.view.Queue = sp.Queue
		h.restore = map[string]party.Member{}
		for _, m := range sp.Members {
			h.restore[m.ID] = m
			if m.ID != s.Peers.Self() {
				ids = append(ids, m.ID)
			}
		}
		noteLocked(h, "Picking up "+sp.Name+"'s party")
		s.publishLocked()
	}
	s.pt.mu.Unlock()
	_ = config.WriteJSON(s.savedPath(), slices.Delete(list, i, i+1))
	failed := s.inviteAll(ids)
	writeJSON(w, map[string]any{"party": v.ID, "notReached": failed})
}

// partyForget: drop a saved party.
func (s *Server) partyForget(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !readJSON(w, r, &req) {
		return
	}
	list := slices.DeleteFunc(s.savedParties(), func(p savedParty) bool { return p.ID == req.ID })
	_ = config.WriteJSON(s.savedPath(), list)
	ok(w)
}
