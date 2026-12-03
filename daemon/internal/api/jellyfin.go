package api

// Native Jellyfin browsing: the TV interface shows the user's libraries itself and plays
// through mpv, so Jellyfin never needs its own web client (or a second sign-in) on the TV.

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"hearth/internal/jellyfin"
)

// jfCard is one movie, show, season or episode, ready to draw.
type jfCard struct {
	ID       string  `json:"id"`
	Type     string  `json:"type"` // Movie | Series | Season | Episode | Video
	Title    string  `json:"title"`
	Subtitle string  `json:"subtitle,omitempty"`
	Overview string  `json:"overview,omitempty"`
	Poster   string  `json:"poster,omitempty"` // 2:3
	Wide     string  `json:"wide,omitempty"`   // 16:9
	Backdrop string  `json:"backdrop,omitempty"`
	Progress float64 `json:"progress,omitempty"` // 0..1
	Position float64 `json:"position,omitempty"` // seconds
	Minutes  int     `json:"minutes,omitempty"`
	Played   bool    `json:"played,omitempty"`
	Year     int     `json:"year,omitempty"`
	Rating   string  `json:"rating,omitempty"`
	Season   int     `json:"season,omitempty"`
	Episode  int     `json:"episode,omitempty"`
	SeriesID string  `json:"seriesId,omitempty"`
}

func jfImg(id, typ, tag string, width int) string {
	if id == "" || tag == "" {
		return ""
	}
	return "/api/jellyfin/image?" + url.Values{"id": {id}, "type": {typ}, "tag": {tag}, "w": {strconv.Itoa(width)}}.Encode()
}

func toCard(it jellyfin.Item) jfCard {
	c := jfCard{ID: it.ID, Type: it.Type, Title: it.Name, Overview: it.Overview, Year: it.ProductionYear,
		Rating: it.OfficialRating, Played: it.UserData.Played, SeriesID: it.SeriesID,
		Season: it.SeasonNumber, Episode: it.EpisodeNumber, Position: it.Position()}
	if d := it.Duration(); d > 0 {
		c.Minutes = int(d/60 + 0.5)
		if p := it.Position(); p > 0 {
			c.Progress = min(p/d, 1)
		}
	}
	switch it.Type {
	case "Episode":
		c.Subtitle = fmt.Sprintf("S%d · E%d", it.SeasonNumber, it.EpisodeNumber)
		if it.SeriesName != "" {
			c.Subtitle = it.SeriesName + " · " + c.Subtitle
		}
		// Episode stills are wide; fall back to the show's art.
		c.Wide = jfImg(it.ID, "Primary", it.ImageTags["Primary"], 640)
		if it.SeriesID != "" {
			c.Poster = jfImg(it.SeriesID, "Primary", it.SeriesPrimaryTag, 400)
		}
	case "Series":
		if it.ChildCount > 0 {
			c.Subtitle = fmt.Sprintf("%d seasons", it.ChildCount)
			if it.ChildCount == 1 {
				c.Subtitle = "1 season"
			}
		}
		c.Poster = jfImg(it.ID, "Primary", it.ImageTags["Primary"], 400)
	default:
		if it.ProductionYear > 0 {
			c.Subtitle = strconv.Itoa(it.ProductionYear)
		}
		c.Poster = jfImg(it.ID, "Primary", it.ImageTags["Primary"], 400)
	}
	if id, typ, tag := it.Backdrop(); id != "" {
		if typ != "Primary" || it.Type == "Episode" { // never stretch a poster across the screen
			c.Backdrop = jfImg(id, typ, tag, 1920)
		}
		if c.Wide == "" {
			c.Wide = jfImg(id, typ, tag, 640)
		}
	}
	return c
}

func toCards(items []jellyfin.Item) []jfCard {
	out := make([]jfCard, 0, len(items))
	for _, it := range items {
		out = append(out, toCard(it))
	}
	return out
}

func (s *Server) jfReady(w http.ResponseWriter) bool {
	if !s.Jellyfin.Connected() {
		jsonErr(w, http.StatusConflict, "Jellyfin isn't connected")
		return false
	}
	return true
}

// jfHome: Continue watching, Next up, and the newest items in each library.
func (s *Server) jfHome(w http.ResponseWriter, r *http.Request) {
	if !s.jfReady(w) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	type lib struct {
		ID     string   `json:"id"`
		Name   string   `json:"name"`
		Type   string   `json:"type"`
		Latest []jfCard `json:"latest"`
	}
	libs, err := s.Jellyfin.Libraries(ctx)
	if err != nil {
		jsonErr(w, http.StatusBadGateway, "Couldn't reach your Jellyfin server")
		return
	}
	resume, _ := s.Jellyfin.Resume(ctx)
	next, _ := s.Jellyfin.NextUp(ctx)
	out := struct {
		Server    string   `json:"server"`
		Resume    []jfCard `json:"resume"`
		NextUp    []jfCard `json:"nextUp"`
		Libraries []lib    `json:"libraries"`
	}{Server: s.Settings.Get().Jellyfin.Server, Resume: toCards(resume), NextUp: toCards(next), Libraries: []lib{}}
	for _, l := range libs {
		latest, _ := s.Jellyfin.Latest(ctx, l.ID)
		out.Libraries = append(out.Libraries, lib{ID: l.ID, Name: l.Name, Type: l.CollectionType, Latest: toCards(latest)})
	}
	writeJSON(w, out)
}

// jfLibrary: every movie/show in one library, a page at a time.
func (s *Server) jfLibrary(w http.ResponseWriter, r *http.Request) {
	if !s.jfReady(w) {
		return
	}
	id := r.URL.Query().Get("id")
	start, _ := strconv.Atoi(r.URL.Query().Get("start"))
	if !safeID.MatchString(id) || start < 0 {
		jsonErr(w, http.StatusBadRequest, "bad library")
		return
	}
	items, total, err := s.Jellyfin.Browse(r.Context(), id, start, 60)
	if err != nil {
		jsonErr(w, http.StatusBadGateway, "Couldn't load this library")
		return
	}
	writeJSON(w, map[string]any{"items": toCards(items), "total": total})
}

// jfItem: one movie, show or episode; for a show also its seasons and one season's episodes.
func (s *Server) jfItem(w http.ResponseWriter, r *http.Request) {
	if !s.jfReady(w) {
		return
	}
	q := r.URL.Query()
	id, season := q.Get("id"), q.Get("season")
	if !safeID.MatchString(id) || (season != "" && !safeID.MatchString(season)) {
		jsonErr(w, http.StatusBadRequest, "bad item")
		return
	}
	ctx := r.Context()
	it, err := s.Jellyfin.Details(ctx, id)
	if err != nil {
		jsonErr(w, http.StatusBadGateway, "Couldn't load this from Jellyfin")
		return
	}
	out := struct {
		Item     jfCard   `json:"item"`
		Seasons  []jfCard `json:"seasons,omitempty"`
		Season   string   `json:"season,omitempty"`
		Episodes []jfCard `json:"episodes,omitempty"`
		Next     *jfCard  `json:"next,omitempty"` // what Play starts, for a show
	}{Item: toCard(it)}
	if it.Type == "Series" {
		seasons, _ := s.Jellyfin.Seasons(ctx, id)
		out.Seasons = toCards(seasons)
		if nx, err := s.Jellyfin.Playable(ctx, id); err == nil && nx.Type == "Episode" {
			c := toCard(nx)
			out.Next = &c
			if season == "" {
				season = nx.SeasonID
			}
		}
		if season == "" && len(seasons) > 0 {
			season = seasons[0].ID
		}
		if season != "" {
			eps, _ := s.Jellyfin.Episodes(ctx, id, season)
			out.Season, out.Episodes = season, toCards(eps)
		}
	}
	writeJSON(w, out)
}

// jfDiscover: Jellyfin servers on the local network, for one-press sign-in.
func (s *Server) jfDiscover(w http.ResponseWriter, r *http.Request) {
	servers := jellyfin.Discover(r.Context(), 1500*time.Millisecond)
	if servers == nil {
		servers = []jellyfin.Server{}
	}
	writeJSON(w, servers)
}
