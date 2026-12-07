package tmdb

// "For You": titles like the ones you watch, and what's popular on the services you have.

import (
	"context"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type listResult struct {
	Results []struct {
		ID       int     `json:"id"`
		Title    string  `json:"title"`
		Name     string  `json:"name"`
		Release  string  `json:"release_date"`
		FirstAir string  `json:"first_air_date"`
		Poster   string  `json:"poster_path"`
		Backdrop string  `json:"backdrop_path"`
		Overview string  `json:"overview"`
		Adult    bool    `json:"adult"`
		Vote     float64 `json:"vote_average"`
	} `json:"results"`
}

func (r listResult) titles(typ string) []Title {
	var out []Title
	for _, x := range r.Results {
		if x.Adult || x.Poster == "" {
			continue
		}
		t := Title{ID: x.ID, Type: typ, Name: x.Title + x.Name, Overview: x.Overview, Poster: "https://image.tmdb.org/t/p/w342" + x.Poster}
		if d := x.Release + x.FirstAir; len(d) >= 4 {
			t.Year = d[:4]
		}
		out = append(out, t)
	}
	return out
}

// Recommendations: titles people who liked this one also liked.
func (c *Client) Recommendations(ctx context.Context, key, typ string, id int, lang string) ([]Title, error) {
	var r listResult
	if err := c.get(ctx, key, "/"+typ+"/"+strconv.Itoa(id)+"/recommendations", url.Values{"language": {lang}}, &r); err != nil {
		return nil, err
	}
	return r.titles(typ), nil
}

// providerIDs: the TMDB ids of Hearth's apps (for "on the services you have").
func providerIDs(appIDs []string) []string {
	var out []string
	for pid, app := range apps {
		for _, a := range appIDs {
			if a == app {
				out = append(out, strconv.Itoa(pid))
			}
		}
	}
	sort.Strings(out)
	return out
}

// Discover: popular titles on these apps in region; family: only family and animation.
func (c *Client) Discover(ctx context.Context, key, typ, region string, appIDs []string, family bool, lang string) ([]Title, error) {
	ids := providerIDs(appIDs)
	if len(ids) == 0 {
		return nil, nil
	}
	q := url.Values{"watch_region": {strings.ToUpper(region)}, "with_watch_providers": {strings.Join(ids, "|")},
		"with_watch_monetization_types": {"flatrate|free|ads"}, "sort_by": {"popularity.desc"}, "language": {lang}, "include_adult": {"false"}}
	if family {
		q.Set("with_genres", "10751|16")
	}
	var r listResult
	if err := c.get(ctx, key, "/discover/"+typ, q, &r); err != nil {
		return nil, err
	}
	return r.titles(typ), nil
}

var provCache sync.Map // "type/id/region" → cachedProv

type cachedProv struct {
	at  time.Time
	out []Provider
}

// Providers: where a title streams in region (cached for a day).
func (c *Client) Providers(ctx context.Context, key, typ string, id int, region string) []Provider {
	k := typ + "/" + strconv.Itoa(id) + "/" + strings.ToUpper(region)
	if v, ok := provCache.Load(k); ok && time.Since(v.(cachedProv).at) < 24*time.Hour {
		return v.(cachedProv).out
	}
	out := c.providers(ctx, key, typ, id, region)
	provCache.Store(k, cachedProv{time.Now(), out})
	return out
}

// Best is the most likely TMDB match for a title seen in your history (a film or show
// name as the streaming site showed it).
func (c *Client) Best(ctx context.Context, key, name, lang string) (*Title, error) {
	var r struct {
		Results []struct {
			ID        int    `json:"id"`
			MediaType string `json:"media_type"`
			Title     string `json:"title"`
			Name      string `json:"name"`
			Poster    string `json:"poster_path"`
		} `json:"results"`
	}
	if err := c.get(ctx, key, "/search/multi", url.Values{"query": {name}, "include_adult": {"false"}, "language": {lang}}, &r); err != nil {
		return nil, err
	}
	for _, x := range r.Results {
		if x.MediaType == "movie" || x.MediaType == "tv" {
			return &Title{ID: x.ID, Type: x.MediaType, Name: x.Title + x.Name}, nil
		}
	}
	return nil, nil
}
