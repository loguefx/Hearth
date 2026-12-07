package api

// Hearth Channels: settings for the Jellyfin library as always-on channels, and tuning in
// (the current programme from the right minute, then the next one, like TV).

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"hearth/internal/config"
	"hearth/internal/player"
)

// channelsGet: the channels, plus what they can be made of (genres, series).
func (s *Server) channelsGet(w http.ResponseWriter, r *http.Request) {
	chans := s.Settings.Get().Channels
	if chans == nil {
		chans = []config.ChannelDef{}
	}
	out := map[string]any{"channels": chans, "connected": s.Jellyfin.Connected()}
	if s.Jellyfin.Connected() {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		genres, _ := s.Jellyfin.Genres(ctx)
		series, _ := s.Jellyfin.Query(ctx, url.Values{"IncludeItemTypes": {"Series"}, "SortBy": {"SortName"}})
		type ref struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		list := []ref{}
		for _, it := range series {
			list = append(list, ref{it.ID, it.Name})
		}
		if genres == nil {
			genres = []string{}
		}
		out["genres"], out["series"] = genres, list
	}
	writeJSON(w, out)
}

// channelsSave: the whole list (new ones get an id, a number and a start time).
func (s *Server) channelsSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Channels []config.ChannelDef `json:"channels"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	used := map[string]bool{}
	for _, c := range req.Channels {
		used[c.Number] = true
	}
	next := 101
	for i := range req.Channels {
		c := &req.Channels[i]
		if c.ID == "" {
			c.ID = randHex(8)
		}
		if c.Epoch == 0 {
			c.Epoch = time.Now().Truncate(time.Hour).Unix()
		}
		if c.Number == "" {
			for used[fmt.Sprint(next)] {
				next++
			}
			c.Number = fmt.Sprint(next)
			used[c.Number] = true
		}
		c.Name = strings.TrimSpace(c.Name)
	}
	if _, err := s.Settings.Update(func(st *config.Settings) error {
		st.Channels = req.Channels
		return nil
	}); err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.Bus.Publish("livetv", nil)
	writeJSON(w, req.Channels)
}

// playChannel tunes in: what's on now, from the right minute; at its end, what's next.
func (s *Server) playChannel(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	slot, d, err := s.LiveTV.Hearth.Now(ctx, id, time.Now())
	if err != nil {
		return err
	}
	it := slot.Item
	prog := it.Name
	if it.SeriesName != "" {
		prog = fmt.Sprintf("%s · S%d E%d · %s", it.SeriesName, it.SeasonNumber, it.EpisodeNumber, it.Name)
	}
	title := strings.TrimSpace(d.Number + " · " + d.Name + " · " + prog)
	c := toCard(it)
	art := cmp.Or(c.Wide, c.Backdrop, c.Poster)
	s.partyNote(&partySource{Kind: "jellyfin", ID: it.ID, Title: title, Artwork: art})
	s.wakeTV()
	return s.Player.Play(player.Request{
		URL: s.Jellyfin.StreamURL(it.ID), Title: title, Artwork: art,
		Start:  time.Since(slot.Start).Seconds(),
		Extras: &player.Extras{Info: s.pauseInfo(it)},
		OnStop: func(pos, dur float64) {
			if dur > 0 && pos >= dur-1 { // the programme ended: the channel carries on
				go func() {
					if err := s.playChannel(id); err != nil {
						s.notice("The channel stopped", err.Error())
					}
				}()
			}
		},
	})
}
