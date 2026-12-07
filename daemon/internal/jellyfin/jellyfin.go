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
	// MaxRating, when it says one (a kids profile is watching), keeps lists of films and
	// shows at or under that rating ("PG").
	MaxRating func() string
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
	ParentLogoID      string            `json:"ParentLogoItemId"`
	ParentLogoTag     string            `json:"ParentLogoImageTag"`
	// Cast and crew (on full item fetches).
	People []Person `json:"People"`
	// Image type → tag → blurhash (a tiny blurred preview shown while the image loads).
	BlurHashes      map[string]map[string]string `json:"ImageBlurHashes"`
	Overview        string                       `json:"Overview"`
	OfficialRating  string                       `json:"OfficialRating"`
	CommunityRating float64                      `json:"CommunityRating"`
	ChildCount      int                          `json:"ChildCount"`
	SeasonID        string                       `json:"SeasonId"`
	UserData        struct {
		PlaybackPositionTicks int64     `json:"PlaybackPositionTicks"`
		LastPlayedDate        time.Time `json:"LastPlayedDate"`
		Played                bool      `json:"Played"`
	} `json:"UserData"`
}

// Person is someone in the cast or crew.
type Person struct {
	ID       string `json:"Id"`
	Name     string `json:"Name"`
	Role     string `json:"Role"` // the character, for actors
	Type     string `json:"Type"` // Actor | GuestStar | Director | …
	ImageTag string `json:"PrimaryImageTag"`
}

// BlurHash of the image with this type and tag ("" when unknown).
func (it Item) BlurHash(typ, tag string) string { return it.BlurHashes[typ][tag] }

// Logo returns (itemID, tag) of the title logo, the show's for an episode.
func (it Item) Logo() (string, string) {
	if t := it.ImageTags["Logo"]; t != "" {
		return it.ID, t
	}
	return it.ParentLogoID, it.ParentLogoTag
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
		return fmt.Errorf("can't reach %s. Check the address, and that Jellyfin is running and on this network", server)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 {
		return fmt.Errorf("wrong username or password")
	}
	if resp.StatusCode == 404 {
		return fmt.Errorf("%s doesn't look like a Jellyfin server", server)
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("the server answered with an error (HTTP %d)", resp.StatusCode)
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
	path = c.rated(method, path)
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

const fields = "&Fields=ParentId&EnableImageTypes=Primary,Backdrop,Thumb,Logo&ImageTypeLimit=1"
const detailFields = "&Fields=ParentId,Overview,ChildCount&EnableImageTypes=Primary,Backdrop,Thumb&ImageTypeLimit=1"

func (c *Client) uid() string { return c.settings.Get().Jellyfin.UserID }

// Library is one of the user's top-level folders (Movies, Shows, …).
type Library struct {
	ID             string `json:"Id"`
	Name           string `json:"Name"`
	CollectionType string `json:"CollectionType"`
}

// Libraries lists the user's video libraries.
func (c *Client) Libraries(ctx context.Context) ([]Library, error) {
	var r struct{ Items []Library }
	if err := c.do(ctx, "GET", "/Users/"+c.uid()+"/Views", nil, &r); err != nil {
		return nil, err
	}
	out := r.Items[:0]
	for _, l := range r.Items {
		switch l.CollectionType {
		case "movies", "tvshows", "homevideos", "musicvideos", "":
			out = append(out, l)
		}
	}
	return out, nil
}

// Latest returns recently added items in a library (shows grouped as series).
func (c *Client) Latest(ctx context.Context, parentID string) ([]Item, error) {
	var items []Item
	err := c.do(ctx, "GET", "/Users/"+c.uid()+"/Items/Latest?Limit=16&ParentId="+url.QueryEscape(parentID)+fields, nil, &items)
	return items, err
}

// NextUp returns the next episode to watch for each show in progress.
func (c *Client) NextUp(ctx context.Context) ([]Item, error) {
	var r struct{ Items []Item }
	err := c.do(ctx, "GET", "/Shows/NextUp?Limit=16&UserId="+c.uid()+fields, nil, &r)
	return r.Items, err
}

// Browse lists a library's movies and shows by name, a page at a time.
func (c *Client) Browse(ctx context.Context, parentID string, start, limit int) ([]Item, int, error) {
	var r struct {
		Items            []Item
		TotalRecordCount int
	}
	q := fmt.Sprintf("/Users/%s/Items?ParentId=%s&Recursive=true&IncludeItemTypes=Movie,Series,Video&SortBy=SortName&SortOrder=Ascending&StartIndex=%d&Limit=%d%s",
		c.uid(), url.QueryEscape(parentID), start, limit, fields)
	err := c.do(ctx, "GET", q, nil, &r)
	return r.Items, r.TotalRecordCount, err
}

// Details is one item with its overview.
func (c *Client) Details(ctx context.Context, id string) (Item, error) {
	var r struct{ Items []Item }
	if err := c.do(ctx, "GET", "/Users/"+c.uid()+"/Items?Ids="+url.QueryEscape(id)+detailFields, nil, &r); err != nil {
		return Item{}, err
	}
	if len(r.Items) == 0 {
		return Item{}, fmt.Errorf("not found on the server")
	}
	return r.Items[0], nil
}

// Seasons lists a show's seasons.
func (c *Client) Seasons(ctx context.Context, seriesID string) ([]Item, error) {
	var r struct{ Items []Item }
	err := c.do(ctx, "GET", "/Shows/"+url.PathEscape(seriesID)+"/Seasons?UserId="+c.uid()+fields, nil, &r)
	return r.Items, err
}

// Episodes lists the episodes of one season of a show.
func (c *Client) Episodes(ctx context.Context, seriesID, seasonID string) ([]Item, error) {
	var r struct{ Items []Item }
	err := c.do(ctx, "GET", "/Shows/"+url.PathEscape(seriesID)+"/Episodes?UserId="+c.uid()+"&SeasonId="+url.QueryEscape(seasonID)+detailFields, nil, &r)
	return r.Items, err
}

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
func (c *Client) ProxyImage(w http.ResponseWriter, r *http.Request, id, typ, tag string, width int) {
	j := c.settings.Get().Jellyfin
	if j.Token == "" {
		http.NotFound(w, r)
		return
	}
	if width < 200 || width > 1920 {
		width = 1280
	}
	u := fmt.Sprintf("%s/Items/%s/Images/%s?maxWidth=%d&quality=85&tag=%s", j.Server, url.PathEscape(id), url.PathEscape(typ), width, url.QueryEscape(tag))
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

// Image downloads an image (e.g. a person's photo) at up to width pixels wide.
func (c *Client) Image(ctx context.Context, id, typ, tag string, width int) ([]byte, error) {
	j := c.settings.Get().Jellyfin
	u := fmt.Sprintf("%s/Items/%s/Images/%s?maxWidth=%d&quality=90&tag=%s", j.Server, url.PathEscape(id), url.PathEscape(typ), width, url.QueryEscape(tag))
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	req.Header.Set("Authorization", c.authHeader(j.Token))
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("image: %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

// Cast is up to n actors for an item, the episode's guest stars after the show's regulars,
// those with photos first.
func (c *Client) Cast(ctx context.Context, it Item, n int) []Person {
	people := it.People
	if it.Type == "Episode" && it.SeriesID != "" {
		if series, err := c.Item(ctx, it.SeriesID); err == nil {
			people = append(series.People, people...)
		}
	}
	var with, without []Person
	seen := map[string]bool{}
	for _, p := range people {
		if (p.Type != "Actor" && p.Type != "GuestStar") || seen[p.ID] {
			continue
		}
		seen[p.ID] = true
		if p.ImageTag != "" {
			with = append(with, p)
		} else {
			without = append(without, p)
		}
	}
	out := append(with, without...)
	return out[:min(n, len(out))]
}

// rated adds the kids profile's rating limit to item lists (Jellyfin's MaxOfficialRating).
func (c *Client) rated(method, path string) string {
	if c.MaxRating == nil || method != "GET" || !strings.Contains(path, "/Items") {
		return path
	}
	r := c.MaxRating()
	if r == "" {
		return path
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + "MaxOfficialRating=" + url.QueryEscape(r)
}

// Query lists the library's items matching q (IncludeItemTypes, SeriesIds via ParentId,
// Genres…), recursively, with run times.
func (c *Client) Query(ctx context.Context, q url.Values) ([]Item, error) {
	var r struct{ Items []Item }
	uid := c.settings.Get().Jellyfin.UserID
	q.Set("Recursive", "true")
	err := c.do(ctx, "GET", "/Users/"+uid+"/Items?"+q.Encode()+strings.Replace(fields, "Fields=ParentId", "Fields=ParentId,Genres,Overview", 1), nil, &r)
	return r.Items, err
}

// Genres of the library's series and films.
func (c *Client) Genres(ctx context.Context) ([]string, error) {
	var r struct{ Items []struct{ Name string } }
	uid := c.settings.Get().Jellyfin.UserID
	err := c.do(ctx, "GET", "/Genres?UserId="+uid+"&IncludeItemTypes=Series,Movie&Recursive=true", nil, &r)
	var out []string
	for _, g := range r.Items {
		out = append(out, g.Name)
	}
	return out, err
}
