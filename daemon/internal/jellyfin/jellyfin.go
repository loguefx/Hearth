// Package jellyfin talks to a Jellyfin server: login, resume list, search, playback reporting.
package jellyfin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"hearth/internal/config"
)

const ticksPerSecond = 10_000_000

type Client struct {
	settings *config.Store
	http     *http.Client
	Version  string
}

func New(s *config.Store, version string) *Client {
	return &Client{settings: s, http: &http.Client{Timeout: 10 * time.Second}, Version: version}
}

type Item struct {
	ID                string            `json:"Id"`
	Name              string            `json:"Name"`
	Type              string            `json:"Type"`
	SeriesName        string            `json:"SeriesName"`
	SeriesID          string            `json:"SeriesId"`
	SeasonNumber      int               `json:"ParentIndexNumber"`
	EpisodeNumber     int               `json:"IndexNumber"`
	ProductionYear    int               `json:"ProductionYear"`
	RunTimeTicks      int64             `json:"RunTimeTicks"`
	ImageTags         map[string]string `json:"ImageTags"`
	BackdropImageTags []string          `json:"BackdropImageTags"`
	ParentBackdropID  string            `json:"ParentBackdropItemId"`
	ParentBackdropTag []string          `json:"ParentBackdropImageTags"`
	ParentThumbID     string            `json:"ParentThumbItemId"`
	ParentThumbTag    string            `json:"ParentThumbImageTag"`
	SeriesPrimaryTag  string            `json:"SeriesPrimaryImageTag"`
	UserData          struct {
		PlaybackPositionTicks int64     `json:"PlaybackPositionTicks"`
		LastPlayedDate        time.Time `json:"LastPlayedDate"`
		Played                bool      `json:"Played"`
	} `json:"UserData"`
}

func (it Item) Position() float64 { return float64(it.UserData.PlaybackPositionTicks) / ticksPerSecond }
func (it Item) Duration() float64 { return float64(it.RunTimeTicks) / ticksPerSecond }

// Backdrop returns (itemID, imageType, tag) for the best wide image.
func (it Item) Backdrop() (string, string, string) {
	switch {
	case len(it.BackdropImageTags) > 0:
		return it.ID, "Backdrop", it.BackdropImageTags[0]
	case it.ParentBackdropID != "" && len(it.ParentBackdropTag) > 0:
		return it.ParentBackdropID, "Backdrop", it.ParentBackdropTag[0]
	case it.ParentThumbID != "":
		return it.ParentThumbID, "Thumb", it.ParentThumbTag
	case it.ImageTags["Thumb"] != "":
		return it.ID, "Thumb", it.ImageTags["Thumb"]
	case it.ImageTags["Primary"] != "":
		return it.ID, "Primary", it.ImageTags["Primary"]
	}
	return "", "", ""
}

func (c *Client) Connected() bool {
	j := c.settings.Get().Jellyfin
	return j.Server != "" && j.Token != "" && j.UserID != ""
}

func (c *Client) authHeader(token string) string {
	s := c.settings.Get()
	h := fmt.Sprintf(`MediaBrowser Client="Hearth", Device=%q, DeviceId=%q, Version=%q`,
		s.TVName, s.Jellyfin.DeviceID, c.Version)
	if token != "" {
		h += fmt.Sprintf(`, Token=%q`, token)
	}
	return h
}

// Login authenticates and stores the session in settings.
func (c *Client) Login(ctx context.Context, server, user, pass string) error {
	server = strings.TrimRight(strings.TrimSpace(server), "/")
	if !strings.HasPrefix(server, "http://") && !strings.HasPrefix(server, "https://") {
		server = "http://" + server
	}
	if _, err := url.Parse(server); err != nil {
		return fmt.Errorf("invalid server address")
	}
	if c.settings.Get().Jellyfin.DeviceID == "" {
		_, _ = c.settings.Update(func(s *config.Settings) error {
			s.Jellyfin.DeviceID = fmt.Sprintf("hearth-%x", time.Now().UnixNano())
			return nil
		})
	}
	body, _ := json.Marshal(map[string]string{"Username": user, "Pw": pass})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, server+"/Users/AuthenticateByName", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", c.authHeader(""))
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("can't reach server: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 {
		return fmt.Errorf("wrong username or password")
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("server said HTTP %d", resp.StatusCode)
	}
	var r struct {
		User        struct{ ID, Name string } `json:"User"`
		AccessToken string                    `json:"AccessToken"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return fmt.Errorf("unexpected reply: %w", err)
	}
	_, err = c.settings.Update(func(s *config.Settings) error {
		s.Jellyfin.Server, s.Jellyfin.UserID, s.Jellyfin.UserName, s.Jellyfin.Token = server, r.User.ID, r.User.Name, r.AccessToken
		return nil
	})
	return err
}

func (c *Client) Logout() error {
	_, err := c.settings.Update(func(s *config.Settings) error {
		s.Jellyfin = config.Jellyfin{DeviceID: s.Jellyfin.DeviceID}
		return nil
	})
	return err
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	j := c.settings.Get().Jellyfin
	if j.Token == "" {
		return fmt.Errorf("jellyfin not connected")
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, j.Server+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", c.authHeader(j.Token))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("jellyfin %s: HTTP %d", path, resp.StatusCode)
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

const fields = "&Fields=ParentId&EnableImageTypes=Primary,Backdrop,Thumb&ImageTypeLimit=1"

func (c *Client) Resume(ctx context.Context) ([]Item, error) {
	var r struct{ Items []Item }
	uid := c.settings.Get().Jellyfin.UserID
	err := c.do(ctx, "GET", "/Users/"+uid+"/Items/Resume?Limit=16&MediaTypes=Video"+fields, nil, &r)
	return r.Items, err
}

func (c *Client) Search(ctx context.Context, q string) ([]Item, error) {
	var r struct{ Items []Item }
	uid := c.settings.Get().Jellyfin.UserID
	err := c.do(ctx, "GET", "/Users/"+uid+"/Items?Recursive=true&Limit=24&IncludeItemTypes=Movie,Series,Episode&searchTerm="+url.QueryEscape(q)+fields, nil, &r)
	return r.Items, err
}

func (c *Client) Item(ctx context.Context, id string) (Item, error) {
	var it Item
	uid := c.settings.Get().Jellyfin.UserID
	err := c.do(ctx, "GET", "/Users/"+uid+"/Items/"+url.PathEscape(id), nil, &it)
	return it, err
}

// Playable resolves a series to its next-up episode; other items are returned as-is.
func (c *Client) Playable(ctx context.Context, id string) (Item, error) {
	it, err := c.Item(ctx, id)
	if err != nil || it.Type != "Series" {
		return it, err
	}
	var r struct{ Items []Item }
	uid := c.settings.Get().Jellyfin.UserID
	if err := c.do(ctx, "GET", "/Shows/NextUp?Limit=1&SeriesId="+url.QueryEscape(id)+"&UserId="+uid, nil, &r); err == nil && len(r.Items) > 0 {
		return r.Items[0], nil
	}
	var eps struct{ Items []Item }
	if err := c.do(ctx, "GET", "/Shows/"+url.PathEscape(id)+"/Episodes?Limit=1&UserId="+uid, nil, &eps); err != nil || len(eps.Items) == 0 {
		return it, fmt.Errorf("no episodes found")
	}
	return eps.Items[0], nil
}

// StreamURL is a direct (no transcode) stream; mpv can play any container/codec.
func (c *Client) StreamURL(id string) string {
	j := c.settings.Get().Jellyfin
	return fmt.Sprintf("%s/Videos/%s/stream?static=true&api_key=%s", j.Server, url.PathEscape(id), url.QueryEscape(j.Token))
}

func (c *Client) Report(ctx context.Context, phase, id string, pos float64, paused bool) error {
	path := map[string]string{"start": "/Sessions/Playing", "progress": "/Sessions/Playing/Progress", "stop": "/Sessions/Playing/Stopped"}[phase]
	return c.do(ctx, "POST", path, map[string]any{
		"ItemId": id, "PositionTicks": int64(pos * ticksPerSecond), "IsPaused": paused,
		"PlayMethod": "DirectPlay", "CanSeek": true,
	}, nil)
}

// ProxyImage streams an image from the server so the token never reaches the browser.
func (c *Client) ProxyImage(w http.ResponseWriter, r *http.Request, id, typ, tag string) {
	j := c.settings.Get().Jellyfin
	if j.Token == "" {
		http.NotFound(w, r)
		return
	}
	u := fmt.Sprintf("%s/Items/%s/Images/%s?maxWidth=1280&quality=85&tag=%s", j.Server, url.PathEscape(id), url.PathEscape(typ), url.QueryEscape(tag))
	req, _ := http.NewRequestWithContext(r.Context(), "GET", u, nil)
	req.Header.Set("Authorization", c.authHeader(j.Token))
	resp, err := c.http.Do(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		http.Error(w, "image unavailable", resp.StatusCode)
		return
	}
	w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = io.Copy(w, resp.Body)
}
