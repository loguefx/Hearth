package api

// "For You": a Home made from what you watch, across every service and your Jellyfin
// library, with no sponsored rows. Rows: your Watchlist; "Because you watched …" (titles
// like the ones in your history, that you can actually watch: on your services or in your
// library); popular on your services; new in your library. Every card says where it is and
// opens there. Needs the user's own TMDB key (Settings); per profile; kids see family titles.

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
	"strings"
	"sync"
	"time"

	"hearth/internal/config"
	"hearth/internal/tmdb"
	"hearth/internal/watch"
)

// fyCard is one title on the For You Home.
type fyCard struct {
	TMDB     int             `json:"tmdbId,omitempty"`
	Type     string          `json:"type"` // movie | tv
	Name     string          `json:"name"`
	Year     string          `json:"year,omitempty"`
	Poster   string          `json:"poster,omitempty"`
	Overview string          `json:"overview,omitempty"`
	Services []tmdb.Provider `json:"services"` // where you can watch it (your apps, your library)
	Listed   bool            `json:"listed,omitempty"`
}

type fyRow struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Items []fyCard `json:"items"`
}

type forYouCache struct {
	mu   sync.Mutex
	rows map[string][]fyRow // by profile
	at   map[string]time.Time
}

func (s *Server) watchlistPath() string {
	return filepath.Join(filepath.Dir(s.Profiles.WatchFile(s.Profiles.Current().ID)), "watchlist.json")
}

func (s *Server) watchlist() []fyCard {
	var list []fyCard
	if b, err := os.ReadFile(s.watchlistPath()); err == nil {
		_ = json.Unmarshal(b, &list)
	}
	return list
}

// watchlistAPI: GET the list; POST {add: card} or {remove: tmdbId}.
func (s *Server) watchlistAPI(w http.ResponseWriter, r *http.Request) {
	list := s.watchlist()
	if r.Method == http.MethodPost {
		var req struct {
			Add    *fyCard `json:"add,omitempty"`
			Remove int     `json:"remove,omitempty"`
		}
		if !readJSON(w, r, &req) {
			return
		}
		if req.Add != nil && req.Add.TMDB != 0 && !slices.ContainsFunc(list, func(c fyCard) bool { return c.TMDB == req.Add.TMDB }) {
			c := *req.Add
			c.Services, c.Listed = nil, true
			list = append([]fyCard{c}, list...)
		}
		if req.Remove != 0 {
			list = slices.DeleteFunc(list, func(c fyCard) bool { return c.TMDB == req.Remove })
		}
		if err := config.WriteJSON(s.watchlistPath(), list); err != nil {
			jsonErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.fy.mu.Lock()
		delete(s.fy.at, s.Profiles.Current().ID) // the Watchlist row changes
		s.fy.mu.Unlock()
		s.Bus.Publish("foryou", nil)
	}
	writeJSON(w, list)
}

// forYou: the rows (made at most every 3 hours per profile; ?fresh=1 makes them now).
func (s *Server) forYou(w http.ResponseWriter, r *http.Request) {
	st := s.Settings.Get()
	if st.TMDBKey == "" {
		writeJSON(w, map[string]any{"needsKey": true, "rows": []fyRow{}})
		return
	}
	pid := s.Profiles.Current().ID
	s.fy.mu.Lock()
	rows, at := s.fy.rows[pid], s.fy.at[pid]
	s.fy.mu.Unlock()
	if rows == nil || time.Since(at) > 3*time.Hour || r.URL.Query().Get("fresh") == "1" {
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		rows = s.makeForYou(ctx, st)
		cancel()
		s.fy.mu.Lock()
		if s.fy.rows == nil {
			s.fy.rows, s.fy.at = map[string][]fyRow{}, map[string]time.Time{}
		}
		s.fy.rows[pid], s.fy.at[pid] = rows, time.Now()
		s.fy.mu.Unlock()
	}
	writeJSON(w, map[string]any{"rows": rows})
}

func (s *Server) makeForYou(ctx context.Context, st config.Settings) []fyRow {
	key, region, lang := st.TMDBKey, cmp.Or(st.Region, "US"), cmp.Or(st.Language, "en-US")
	_, kids := s.kid()
	mine := st.Installed // the apps you have
	listed := map[int]bool{}
	var rows []fyRow

	// Your Watchlist, with where each one is now.
	if wl := s.watchlist(); len(wl) > 0 {
		for i := range wl {
			listed[wl[i].TMDB] = true
			wl[i].Services = s.whereToWatch(ctx, key, wl[i].Type, wl[i].TMDB, wl[i].Name, wl[i].Year, region, mine)
		}
		rows = append(rows, fyRow{ID: "watchlist", Title: "Your Watchlist", Items: wl})
	}

	// "Because you watched": the latest different titles in your history, every service.
	seen := map[int]bool{}
	for id := range listed { // (already on the Watchlist row)
		seen[id] = true
	}
	var seeds []string
	for _, e := range s.historyTitles(ctx) {
		if len(seeds) == 3 {
			break
		}
		seeds = append(seeds, e)
	}
	results := make([]fyRow, len(seeds))
	var wg sync.WaitGroup
	for i, name := range seeds {
		wg.Add(1)
		go func(i int, name string) {
			defer wg.Done()
			t, err := s.TMDB.Best(ctx, key, name, lang)
			if err != nil || t == nil {
				return
			}
			recs, _ := s.TMDB.Recommendations(ctx, key, t.Type, t.ID, lang)
			results[i] = fyRow{ID: fmt.Sprintf("because-%d", t.ID), Title: "Because you watched " + t.Name,
				Items: s.watchable(ctx, key, recs, region, mine, kids, 12)}
		}(i, name)
	}
	wg.Wait()
	for _, row := range results {
		var items []fyCard
		for _, c := range row.Items { // (a title only once on the page)
			if !seen[c.TMDB] {
				seen[c.TMDB] = true
				c.Listed = listed[c.TMDB]
				items = append(items, c)
			}
		}
		if len(items) >= 3 {
			row.Items = items
			rows = append(rows, row)
		}
	}

	// Popular on the services you have.
	var pop []tmdb.Title
	for _, typ := range []string{"tv", "movie"} {
		t, _ := s.TMDB.Discover(ctx, key, typ, region, mine, kids, lang)
		pop = append(pop, t...)
	}
	if len(pop) > 0 {
		var items []fyCard
		for _, c := range s.watchable(ctx, key, interleave(pop), region, mine, kids, 16) {
			if !seen[c.TMDB] {
				seen[c.TMDB] = true
				c.Listed = listed[c.TMDB]
				items = append(items, c)
			}
		}
		if len(items) > 0 {
			rows = append(rows, fyRow{ID: "popular", Title: "Popular on your services", Items: items})
		}
	}

	// New in your library, not watched yet.
	if s.Jellyfin.Connected() {
		items, _ := s.Jellyfin.Query(ctx, url.Values{"IncludeItemTypes": {"Movie,Series"}, "Filters": {"IsUnplayed"},
			"SortBy": {"DateCreated"}, "SortOrder": {"Descending"}, "Limit": {"16"}})
		var cards []fyCard
		for _, it := range items {
			if kids && !s.familyRating(it.OfficialRating) {
				continue
			}
			c := toCard(it)
			cards = append(cards, fyCard{Type: map[bool]string{true: "tv", false: "movie"}[it.Type == "Series"], Name: it.Name,
				Year: yearOf(it.ProductionYear), Poster: cmp.Or(c.Poster, c.Wide), Overview: it.Overview,
				Services: []tmdb.Provider{{AppID: "jellyfin", Name: "Your library", ItemID: it.ID}}})
		}
		if len(cards) > 0 {
			rows = append(rows, fyRow{ID: "library", Title: "New in your library", Items: cards})
		}
	}
	return rows
}

func yearOf(y int) string {
	if y == 0 {
		return ""
	}
	return fmt.Sprint(y)
}

// interleave mixes shows and films (both lists popular-first).
func interleave(ts []tmdb.Title) []tmdb.Title {
	var tv, mv []tmdb.Title
	for _, t := range ts {
		if t.Type == "tv" {
			tv = append(tv, t)
		} else {
			mv = append(mv, t)
		}
	}
	var out []tmdb.Title
	for i := 0; i < max(len(tv), len(mv)); i++ {
		if i < len(tv) {
			out = append(out, tv[i])
		}
		if i < len(mv) {
			out = append(out, mv[i])
		}
	}
	return out
}

// historyTitles: show and film names from your history, newest first, one each (streaming
// apps, Jellyfin, your files).
func (s *Server) historyTitles(ctx context.Context) []string {
	var out []string
	seen := map[string]bool{}
	add := func(n string) {
		k := strings.ToLower(strings.TrimSpace(n))
		if k != "" && !seen[k] {
			seen[k] = true
			out = append(out, n)
		}
	}
	entries := s.Watch.List()
	slices.SortFunc(entries, func(a, b watch.Entry) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	for _, e := range entries {
		if e.Source != "local" && !e.Live {
			add(e.Title)
		}
	}
	if s.Jellyfin.Connected() {
		items, _ := s.Jellyfin.Query(ctx, url.Values{"IncludeItemTypes": {"Movie,Episode"}, "Filters": {"IsPlayed"},
			"SortBy": {"DatePlayed"}, "SortOrder": {"Descending"}, "Limit": {"10"}})
		for _, it := range items {
			add(cmp.Or(it.SeriesName, it.Name))
		}
	}
	return out
}

// watchable keeps the titles you can actually watch (on your apps or in your library),
// with where, up to n.
func (s *Server) watchable(ctx context.Context, key string, ts []tmdb.Title, region string, mine []string, kids bool, n int) []fyCard {
	if len(ts) > 3*n {
		ts = ts[:3*n]
	}
	cards := make([]*fyCard, len(ts))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for i, t := range ts {
		wg.Add(1)
		go func(i int, t tmdb.Title) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			where := s.whereToWatch(ctx, key, t.Type, t.ID, t.Name, t.Year, region, mine)
			if len(where) == 0 {
				return
			}
			cards[i] = &fyCard{TMDB: t.ID, Type: t.Type, Name: t.Name, Year: t.Year, Poster: t.Poster, Overview: t.Overview, Services: where}
		}(i, t)
	}
	wg.Wait()
	var out []fyCard
	for _, c := range cards {
		if c != nil && len(out) < n {
			out = append(out, *c)
		}
	}
	return out
}

// whereToWatch: your library first (it's yours), then your apps that carry it.
func (s *Server) whereToWatch(ctx context.Context, key, typ string, id int, name, year, region string, mine []string) []tmdb.Provider {
	var out []tmdb.Provider
	if s.Jellyfin.Connected() {
		if items, err := s.Jellyfin.Search(ctx, name); err == nil {
			for _, it := range items {
				sameType := (typ == "tv") == (it.Type == "Series")
				if sameType && strings.EqualFold(it.Name, name) && (year == "" || it.ProductionYear == 0 || yearOf(it.ProductionYear) == year) {
					out = append(out, tmdb.Provider{AppID: "jellyfin", Name: "Your library", ItemID: it.ID})
					break
				}
			}
		}
	}
	if id != 0 {
		for _, p := range s.TMDB.Providers(ctx, key, typ, id, region) {
			if p.AppID != "" && slices.Contains(mine, p.AppID) {
				out = append(out, p)
			}
		}
	}
	return out
}

// familyRating: fine for a kids profile.
func (s *Server) familyRating(r string) bool {
	switch strings.ToUpper(r) {
	case "", "G", "TV-Y", "TV-Y7", "TV-G", "PG", "TV-PG", "U", "0", "6":
		return true
	}
	return false
}

// forYouOpen: open a card where it is (Jellyfin: its page; an app: the title in the app).
func (s *Server) forYouOpen(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AppID, ItemID, Name string
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.AppID == "jellyfin" && req.ItemID != "" {
		if err := s.playJellyfinAt(req.ItemID, 0, false); err != nil {
			jsonErr(w, http.StatusBadGateway, err.Error())
			return
		}
		ok(w)
		return
	}
	u := tmdb.SearchURL(req.AppID, clip(req.Name, 200))
	if u == "" {
		jsonErr(w, http.StatusBadRequest, "can't open that app at a title")
		return
	}
	if err := s.openApp(req.AppID, u); err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w)
}
