package api

// "New for you": new episodes, new seasons and episodes airing this week, for the shows
// you watch in streaming apps (from Continue-watching history, per profile), with air
// dates from TMDB. Opens the show in the app you watch it on.

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"hearth/internal/tmdb"
	"hearth/internal/watch"
)

type newItem struct {
	Show     string `json:"show"`
	AppID    string `json:"appId"`
	AppName  string `json:"appName"`
	Color    string `json:"color"`
	Ink      string `json:"ink"`
	Kind     string `json:"kind"`  // new-season | new-episode | upcoming
	Label    string `json:"label"` // "New episode", "Tomorrow", …
	Episode  string `json:"episode,omitempty"`
	Poster   string `json:"poster,omitempty"`
	Backdrop string `json:"backdrop,omitempty"`
	Date     string `json:"date"`
	URL      string `json:"url"`
}

// episodic: the history entry looks like a series (so films aren't matched to shows).
var episodic = regexp.MustCompile(`(?i)\bS\d+\b|\bS\d+\s*[·:.-]?\s*E\d+|season|episode|\bep\.?\s*\d+|\bE\d+\b`)

func sameName(a, b string) bool {
	norm := func(s string) string {
		s = strings.NewReplacer("'", "", "’", "").Replace(strings.ToLower(s)) // "Grey's" = "Greys"
		return strings.Join(strings.FieldsFunc(s, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
		}), " ")
	}
	return norm(a) == norm(b)
}

// classify decides what's new about show for someone who last watched it at lastWatched.
func classify(show *tmdb.Show, lastWatched, now time.Time) (kind, label, episode, date string, ok bool) {
	day := func(s string) (time.Time, bool) {
		t, err := time.ParseInLocation("2006-01-02", s, now.Location())
		return t, err == nil
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if l := show.Last; l != nil {
		if aired, ok := day(l.AirDate); ok && !aired.After(today) && today.Sub(aired) <= 7*24*time.Hour &&
			aired.After(lastWatched.Truncate(24*time.Hour).Add(-24*time.Hour)) {
			ep := fmt.Sprintf("S%d E%d", l.Season, l.Number)
			if l.Number == 1 {
				return "new-season", fmt.Sprintf("Season %d is here", l.Season), ep, l.AirDate, true
			}
			return "new-episode", "New episode", ep, l.AirDate, true
		}
	}
	if n := show.Next; n != nil {
		if d, ok := day(n.AirDate); ok && !d.Before(today) {
			days := int(d.Sub(today).Hours() / 24)
			if days <= 6 {
				label := d.Weekday().String()
				switch days {
				case 0:
					label = "Today"
				case 1:
					label = "Tomorrow"
				}
				if n.Number == 1 {
					label += " · new season"
				}
				return "upcoming", label, fmt.Sprintf("S%d E%d", n.Season, n.Number), n.AirDate, true
			}
		}
	}
	return "", "", "", "", false
}

func (s *Server) whatsNew(w http.ResponseWriter, r *http.Request) {
	st := s.Settings.Get()
	if st.TMDBKey == "" {
		writeJSON(w, map[string]any{"enabled": false, "items": []newItem{}})
		return
	}
	// The shows you watch in streaming apps, most recent first, one per app and title.
	type pick struct{ e watch.Entry }
	var picks []pick
	seen := map[string]bool{}
	for _, e := range s.Watch.List() {
		k := e.AppID + "|" + strings.ToLower(e.Title)
		if e.Source != "web" || e.Title == "" || seen[k] || !episodic.MatchString(e.Subtitle+" "+e.URL) {
			continue
		}
		seen[k] = true
		picks = append(picks, pick{e})
		if len(picks) == 12 {
			break
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	now := time.Now()
	var mu sync.Mutex
	var wg sync.WaitGroup
	items := []newItem{}
	for _, p := range picks {
		wg.Add(1)
		go func(e watch.Entry) {
			defer wg.Done()
			show, err := s.TMDB.FindShow(ctx, st.TMDBKey, e.Title, st.Language)
			if err != nil || show == nil || !sameName(show.Name, e.Title) {
				return
			}
			kind, label, ep, date, ok := classify(show, e.UpdatedAt, now)
			if !ok {
				return
			}
			app, _ := s.Catalog.Get(e.AppID)
			it := newItem{Show: show.Name, AppID: e.AppID, AppName: app.Name, Color: app.Color, Ink: app.Ink, Kind: kind,
				Label: label, Episode: ep, Poster: show.Poster, Backdrop: show.Backdrop, Date: date,
				URL: cmp.Or(e.ShowURL, tmdb.SearchURL(e.AppID, show.Name), e.URL)}
			mu.Lock()
			items = append(items, it)
			mu.Unlock()
		}(p.e)
	}
	wg.Wait()
	rank := map[string]int{"new-season": 0, "new-episode": 1, "upcoming": 2}
	slices.SortFunc(items, func(a, b newItem) int {
		if c := cmp.Compare(rank[a.Kind], rank[b.Kind]); c != 0 {
			return c
		}
		if a.Kind == "upcoming" {
			return cmp.Compare(a.Date, b.Date) // soonest first
		}
		return cmp.Compare(b.Date, a.Date) // newest first
	})
	writeJSON(w, map[string]any{"enabled": true, "items": items})
}
