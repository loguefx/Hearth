package tmdb

// Air dates for "what's new for me": the latest and next episode of a show.

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Episode is one aired or upcoming episode.
type Episode struct {
	Season  int    `json:"season"`
	Number  int    `json:"number"`
	Name    string `json:"name"`
	AirDate string `json:"airDate"` // YYYY-MM-DD
}

// Show is what TMDB knows about a series' schedule.
type Show struct {
	ID       int      `json:"id"`
	Name     string   `json:"name"`
	Poster   string   `json:"poster,omitempty"`
	Backdrop string   `json:"backdrop,omitempty"`
	Last     *Episode `json:"last,omitempty"`
	Next     *Episode `json:"next,omitempty"`
	Status   string   `json:"status"` // Returning Series | Ended | …
}

type cachedShow struct {
	at   time.Time
	show *Show
}

// FindShow looks a series up by name (the best match) with its latest and next episodes.
// Results are kept 6 hours.
func (c *Client) FindShow(ctx context.Context, key, name, lang string) (*Show, error) {
	ck := "show|" + lang + "|" + strings.ToLower(strings.TrimSpace(name))
	c.mu.Lock()
	if c.shows == nil {
		c.shows = map[string]cachedShow{}
	}
	if hit, ok := c.shows[ck]; ok && time.Since(hit.at) < 6*time.Hour {
		c.mu.Unlock()
		return hit.show, nil
	}
	c.mu.Unlock()

	var r struct {
		Results []struct {
			ID   int     `json:"id"`
			Name string  `json:"name"`
			Pop  float64 `json:"popularity"`
		} `json:"results"`
	}
	if err := c.get(ctx, key, "/search/tv", url.Values{"query": {name}, "language": {lang}}, &r); err != nil {
		return nil, err
	}
	var show *Show
	if len(r.Results) > 0 {
		// Prefer an exact name match, else TMDB's first (most relevant) result.
		id := r.Results[0].ID
		for _, x := range r.Results {
			if strings.EqualFold(x.Name, strings.TrimSpace(name)) {
				id = x.ID
				break
			}
		}
		var d struct {
			ID       int    `json:"id"`
			Name     string `json:"name"`
			Poster   string `json:"poster_path"`
			Backdrop string `json:"backdrop_path"`
			Status   string `json:"status"`
			Last     *ep    `json:"last_episode_to_air"`
			Next     *ep    `json:"next_episode_to_air"`
		}
		if err := c.get(ctx, key, "/tv/"+strconv.Itoa(id), url.Values{"language": {lang}}, &d); err != nil {
			return nil, err
		}
		show = &Show{ID: d.ID, Name: d.Name, Status: d.Status, Last: d.Last.episode(), Next: d.Next.episode()}
		if d.Poster != "" {
			show.Poster = "https://image.tmdb.org/t/p/w342" + d.Poster
		}
		if d.Backdrop != "" {
			show.Backdrop = "https://image.tmdb.org/t/p/w780" + d.Backdrop
		}
	}
	c.mu.Lock()
	c.shows[ck] = cachedShow{time.Now(), show}
	c.mu.Unlock()
	return show, nil
}

type ep struct {
	Season  int    `json:"season_number"`
	Number  int    `json:"episode_number"`
	Name    string `json:"name"`
	AirDate string `json:"air_date"`
}

func (e *ep) episode() *Episode {
	if e == nil || e.AirDate == "" {
		return nil
	}
	return &Episode{e.Season, e.Number, e.Name, e.AirDate}
}
