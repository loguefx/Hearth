// Package tmdb looks films and shows up in The Movie Database (themoviedb.org) and finds
// which streaming services carry them in the viewer's country, so Search can say
// "On Netflix, Hulu" and open the right app. It needs the user's own (free) TMDB API key.
package tmdb

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Title is one film or show.
type Title struct {
	ID       int        `json:"id"`
	Type     string     `json:"type"` // movie | tv
	Name     string     `json:"name"`
	Year     string     `json:"year,omitempty"`
	Poster   string     `json:"poster,omitempty"`
	Overview string     `json:"overview,omitempty"`
	Services []Provider `json:"services"` // subscription / free services, best first
}

// Provider is a service carrying a title, mapped to Hearth's app when it has one.
type Provider struct {
	AppID string `json:"appId,omitempty"`
	Name  string `json:"name"`
	// ItemID: the title in your own Jellyfin library (AppID "jellyfin").
	ItemID string `json:"itemId,omitempty"`
}

// apps maps TMDB provider ids to Hearth catalog apps.
var apps = map[int]string{
	8: "netflix", 1796: "netflix", 9: "prime-video", 119: "prime-video", 337: "disney-plus", 15: "hulu",
	1899: "hbo-max", 384: "hbo-max", 386: "peacock", 387: "peacock", 531: "paramount-plus", 582: "paramount-plus",
	350: "apple-tv", 283: "crunchyroll", 73: "tubi", 300: "pluto-tv", 192: "youtube", 188: "youtube",
}

// SearchURL opens an app's own search for a title (where the service has one).
func SearchURL(appID, q string) string {
	e := url.QueryEscape(q)
	p := url.PathEscape(q)
	switch appID {
	case "netflix":
		return "https://www.netflix.com/search?q=" + e
	case "prime-video":
		return "https://www.amazon.com/gp/video/search?phrase=" + e
	case "disney-plus":
		return "https://www.disneyplus.com/search?q=" + e
	case "hulu":
		return "https://www.hulu.com/search?q=" + e
	case "hbo-max":
		return "https://play.max.com/search?q=" + e
	case "peacock":
		return "https://www.peacocktv.com/search?q=" + e
	case "paramount-plus":
		return "https://www.paramountplus.com/search/?q=" + e
	case "apple-tv":
		return "https://tv.apple.com/search?term=" + e
	case "crunchyroll":
		return "https://www.crunchyroll.com/search?q=" + e
	case "tubi":
		return "https://tubitv.com/search/" + p
	case "pluto-tv":
		return "https://pluto.tv/search/details?query=" + e
	case "youtube":
		return "https://www.youtube.com/tv#/search?q=" + e
	}
	return ""
}

type Client struct {
	HTTP *http.Client
	Base string // https://api.themoviedb.org/3 (tests point it elsewhere)

	mu    sync.Mutex
	cache map[string]cached
	shows map[string]cachedShow
}

type cached struct {
	at  time.Time
	out []Title
}

func New() *Client {
	base := "https://api.themoviedb.org/3"
	if v := os.Getenv("HEARTH_TMDB_URL"); v != "" { // tests
		base = v
	}
	return &Client{HTTP: &http.Client{Timeout: 6 * time.Second}, Base: base, cache: map[string]cached{}}
}

func (c *Client) get(ctx context.Context, key, path string, q url.Values, out any) error {
	if q == nil {
		q = url.Values{}
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", c.Base+path, nil)
	// A v4 "read access token" (a long JWT) goes in the header; a v3 API key in the URL.
	if strings.HasPrefix(key, "eyJ") {
		req.Header.Set("Authorization", "Bearer "+key)
	} else {
		q.Set("api_key", key)
	}
	req.URL.RawQuery = q.Encode()
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 {
		return fmt.Errorf("TMDB didn't accept the key")
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("TMDB: %s", resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Search finds up to 6 films and shows matching q, with the services that carry them in
// region (an ISO country code such as "US").
func (c *Client) Search(ctx context.Context, key, q, region, lang string) ([]Title, error) {
	region = strings.ToUpper(region)
	ck := region + "|" + lang + "|" + strings.ToLower(strings.TrimSpace(q))
	c.mu.Lock()
	if hit, ok := c.cache[ck]; ok && time.Since(hit.at) < 10*time.Minute {
		c.mu.Unlock()
		return hit.out, nil
	}
	c.mu.Unlock()

	var r struct {
		Results []struct {
			ID        int     `json:"id"`
			MediaType string  `json:"media_type"`
			Title     string  `json:"title"`
			Name      string  `json:"name"`
			Release   string  `json:"release_date"`
			FirstAir  string  `json:"first_air_date"`
			Poster    string  `json:"poster_path"`
			Overview  string  `json:"overview"`
			Pop       float64 `json:"popularity"`
		} `json:"results"`
	}
	if err := c.get(ctx, key, "/search/multi", url.Values{"query": {q}, "include_adult": {"false"}, "language": {lang}}, &r); err != nil {
		return nil, err
	}
	var out []Title
	for _, x := range r.Results {
		if (x.MediaType != "movie" && x.MediaType != "tv") || x.Poster == "" {
			continue
		}
		t := Title{ID: x.ID, Type: x.MediaType, Name: x.Title + x.Name, Overview: x.Overview,
			Poster: "https://image.tmdb.org/t/p/w342" + x.Poster}
		if d := x.Release + x.FirstAir; len(d) >= 4 {
			t.Year = d[:4]
		}
		out = append(out, t)
		if len(out) == 6 {
			break
		}
	}
	var wg sync.WaitGroup
	for i := range out {
		wg.Add(1)
		go func(t *Title) {
			defer wg.Done()
			t.Services = c.providers(ctx, key, t.Type, t.ID, region)
		}(&out[i])
	}
	wg.Wait()
	c.mu.Lock()
	if len(c.cache) > 200 {
		c.cache = map[string]cached{}
	}
	c.cache[ck] = cached{time.Now(), out}
	c.mu.Unlock()
	return out, nil
}

func (c *Client) providers(ctx context.Context, key, typ string, id int, region string) []Provider {
	type prov struct {
		ID       int    `json:"provider_id"`
		Name     string `json:"provider_name"`
		Priority int    `json:"display_priority"`
	}
	var r struct {
		Results map[string]struct {
			Flatrate []prov `json:"flatrate"`
			Free     []prov `json:"free"`
			Ads      []prov `json:"ads"`
		} `json:"results"`
	}
	if err := c.get(ctx, key, "/"+typ+"/"+strconv.Itoa(id)+"/watch/providers", nil, &r); err != nil {
		return nil
	}
	reg := r.Results[strings.ToUpper(region)]
	out := []Provider{}
	seen := map[string]bool{}
	for _, list := range [][]prov{reg.Flatrate, reg.Free, reg.Ads} {
		for _, p := range list {
			app := apps[p.ID]
			k := app
			if k == "" {
				k = p.Name
			}
			if seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, Provider{AppID: app, Name: p.Name})
		}
	}
	return out
}
