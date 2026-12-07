package api

// Live TV: the guide, watching a channel, and recordings.

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"hearth/internal/config"
	"hearth/internal/livetv"
	"hearth/internal/player"
)

type liveCache struct {
	mu    sync.Mutex
	progs map[string]livetv.Program
}

func (s *Server) liveGuide(w http.ResponseWriter, r *http.Request) {
	hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
	if hours <= 0 {
		hours = 3
	}
	hours = min(hours, 12)
	from := time.Now().Truncate(30 * time.Minute)
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	chs, progs, errs := s.LiveTV.Guide(ctx, from, from.Add(time.Duration(hours)*time.Hour))
	s.lc.mu.Lock()
	s.lc.progs = map[string]livetv.Program{}
	for _, p := range progs {
		s.lc.progs[p.ID] = p
	}
	s.lc.mu.Unlock()
	if chs == nil {
		chs = []livetv.Channel{}
	}
	if progs == nil {
		progs = []livetv.Program{}
	}
	if errs == nil {
		errs = []string{}
	}
	writeJSON(w, map[string]any{"from": from, "hours": hours, "channels": chs, "programs": progs, "errors": errs})
}

func (s *Server) livePlay(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.appAllowed("live-tv", "Live TV"); err != nil {
		jsonErr(w, http.StatusForbidden, err.Error())
		return
	}
	if strings.HasPrefix(req.ID, "hc:") { // a Hearth Channel
		if err := s.playChannel(req.ID); err != nil {
			jsonErr(w, http.StatusBadGateway, err.Error())
			return
		}
		ok(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	ch, u, done, err := s.LiveTV.Play(ctx, req.ID)
	if err != nil {
		jsonErr(w, http.StatusBadGateway, err.Error())
		return
	}
	s.wakeTV()
	title := strings.TrimSpace(ch.Number + " · " + ch.Name)
	s.partyNote(&partySource{Kind: "live", ID: req.ID, Title: title})
	if err := s.Player.Play(player.Request{URL: u, Title: title, Live: true, OnStop: func(float64, float64) { done() }}); err != nil {
		done()
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w)
}

func (s *Server) liveRecord(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !readJSON(w, r, &req) {
		return
	}
	s.lc.mu.Lock()
	p, found := s.lc.progs[req.ID]
	s.lc.mu.Unlock()
	if !found {
		jsonErr(w, http.StatusNotFound, "open the guide again")
		return
	}
	if err := s.LiveTV.Record(r.Context(), p); err != nil {
		jsonErr(w, http.StatusBadGateway, err.Error())
		return
	}
	s.Bus.Publish("livetv", nil)
	ok(w)
}

func (s *Server) liveRecordings(w http.ResponseWriter, r *http.Request) {
	l := s.LiveTV.Recordings(r.Context())
	if l == nil {
		l = []livetv.Recording{}
	}
	writeJSON(w, l)
}

func (s *Server) liveCancel(w http.ResponseWriter, r *http.Request) {
	var req idReq
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.LiveTV.Cancel(r.Context(), req.ID); err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Bus.Publish("livetv", nil)
	ok(w)
}

// liveTuner adds an HDHomeRun by address (when it isn't found by itself).
func (s *Server) liveTuner(w http.ResponseWriter, r *http.Request) {
	var req struct{ Address string }
	if !readJSON(w, r, &req) {
		return
	}
	a := strings.TrimSpace(req.Address)
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	d, err := livetv.NewHDHomeRun(a).Device(ctx)
	if err != nil {
		jsonErr(w, http.StatusBadGateway, "No HDHomeRun answered at "+a)
		return
	}
	_, _ = s.Settings.Update(func(st *config.Settings) error {
		for _, x := range st.Tuners {
			if x == a {
				return nil
			}
		}
		st.Tuners = append(st.Tuners, a)
		return nil
	})
	writeJSON(w, map[string]string{"name": d.Name})
}
