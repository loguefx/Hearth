package livetv

// Channel lists: any M3U playlist of live streams with an XMLTV guide (your IPTV service,
// an ErsatzTV / Tunarr server, a broadcaster's list), and Free TV: iptv-org's open list of
// channels that broadcasters stream for free, by country. Streams that go through
// redirectors for commercial free-TV services are left out: those services ask people to
// use their own apps (Pluto TV and Tubi are in the app store).

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// M3U is one channel list.
type M3U struct {
	ID       string // short, stable (part of channel ids)
	Title    string // "Free TV", "My IPTV"
	URL      string
	GuideURL string // XMLTV (.xml or .xml.gz); "" = the playlist's own x-tvg-url
	NumberAt int    // channel numbers start here when the list has none (Free TV: 2000)
	Skip     func(streamURL string) bool

	mu       sync.Mutex
	chs      []Channel
	streams  map[string]string // channel id → stream URL
	tvgIDs   map[string]string // tvg-id → channel id
	chAt     time.Time
	progs    []Program
	guideAt  time.Time
	guideURL string
	client   *http.Client
}

func (m *M3U) Name() string { return m.Title }

func (m *M3U) http() *http.Client {
	if m.client == nil {
		m.client = &http.Client{Timeout: 60 * time.Second}
	}
	return m.client
}

func (m *M3U) get(ctx context.Context, u string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Hearth-TV")
	resp, err := m.http().Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s answered %s", hostOf(u), resp.Status)
	}
	var r io.ReadCloser = resp.Body
	if strings.HasSuffix(strings.ToLower(u), ".gz") || resp.Header.Get("Content-Type") == "application/gzip" {
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			resp.Body.Close()
			return nil, err
		}
		r = readCloser{gz, resp.Body}
	}
	return r, nil
}

type readCloser struct {
	io.Reader
	body io.Closer
}

func (r readCloser) Close() error { return r.body.Close() }

func hostOf(u string) string {
	if p, err := url.Parse(u); err == nil {
		return p.Host
	}
	return u
}

// Channels: the playlist's channels (fetched at most every 6 hours).
func (m *M3U) Channels(ctx context.Context) ([]Channel, error) {
	m.mu.Lock()
	if m.chs != nil && time.Since(m.chAt) < 6*time.Hour {
		out := append([]Channel(nil), m.chs...)
		m.mu.Unlock()
		return out, nil
	}
	m.mu.Unlock()
	body, err := m.get(ctx, m.URL)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	pl, err := ParseM3U(body)
	if err != nil {
		return nil, err
	}
	chs := []Channel{}
	streams, ids := map[string]string{}, map[string]string{}
	seen := map[string]bool{}
	for i, e := range pl.Entries {
		if m.Skip != nil && m.Skip(e.URL) {
			continue
		}
		key := e.TvgID
		if key == "" {
			key = e.URL
		}
		h := fnv.New32a()
		h.Write([]byte(key))
		id := fmt.Sprintf("m3u:%s:%x", m.ID, h.Sum32())
		if seen[id] {
			continue
		}
		seen[id] = true
		num := e.Number
		if num == "" {
			num = strconv.Itoa(m.NumberAt + i + 1)
		}
		chs = append(chs, Channel{ID: id, Number: num, Name: cleanName(e.Name), Logo: e.Logo, HD: strings.Contains(e.Name, "1080") || strings.Contains(e.Name, "720"), Source: m.Title})
		streams[id] = e.URL
		if e.TvgID != "" {
			ids[e.TvgID] = id
		}
	}
	m.mu.Lock()
	m.chs, m.streams, m.tvgIDs, m.chAt = chs, streams, ids, time.Now()
	if m.guideURL == "" {
		m.guideURL = m.GuideURL
		if m.guideURL == "" {
			m.guideURL = pl.Guide
		}
	}
	m.mu.Unlock()
	return chs, nil
}

// Guide: programmes from the XMLTV guide, for this list's channels (fetched at most every
// 6 hours; the next 24 hours kept).
func (m *M3U) Guide(ctx context.Context, from, to time.Time) ([]Program, error) {
	if _, err := m.Channels(ctx); err != nil {
		return nil, err
	}
	m.mu.Lock()
	fresh := m.progs != nil && time.Since(m.guideAt) < 6*time.Hour
	gu, ids := m.guideURL, m.tvgIDs
	m.mu.Unlock()
	if !fresh && gu != "" {
		body, err := m.get(ctx, gu)
		if err != nil {
			return nil, err
		}
		progs, err := ParseXMLTV(body, ids, time.Now().Add(-3*time.Hour), time.Now().Add(24*time.Hour))
		body.Close()
		if err != nil {
			return nil, err
		}
		m.mu.Lock()
		m.progs, m.guideAt = progs, time.Now()
		m.mu.Unlock()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Program
	for _, p := range m.progs {
		if p.End.After(from) && p.Start.Before(to) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *M3U) Stream(ctx context.Context, ch Channel) (string, func(), error) {
	if _, err := m.Channels(ctx); err != nil {
		return "", nil, err
	}
	m.mu.Lock()
	u, ok := m.streams[ch.ID]
	m.mu.Unlock()
	if !ok {
		return "", nil, errors.New("that channel left the list")
	}
	return u, func() {}, nil
}

// --- parsing ---

// Playlist is a parsed M3U.
type Playlist struct {
	Guide   string // x-tvg-url
	Entries []Entry
}

// Entry is one channel in an M3U.
type Entry struct {
	Name, URL, TvgID, Logo, Group, Number string
}

// ParseM3U reads an extended M3U (#EXTINF lines with tvg-* attributes, then the URL).
func ParseM3U(r io.Reader) (Playlist, error) {
	var pl Playlist
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	var cur *Entry
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if first {
			first = false
			if !strings.HasPrefix(line, "#EXTM3U") {
				return pl, errors.New("not an M3U playlist")
			}
			pl.Guide = attr(line, "x-tvg-url")
			if pl.Guide == "" {
				pl.Guide = attr(line, "url-tvg")
			}
			if i := strings.IndexByte(pl.Guide, ','); i > 0 { // several guides: the first
				pl.Guide = pl.Guide[:i]
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "#EXTINF"):
			e := Entry{TvgID: attr(line, "tvg-id"), Logo: attr(line, "tvg-logo"), Group: attr(line, "group-title"), Number: attr(line, "tvg-chno")}
			if i := lastComma(line); i >= 0 {
				e.Name = strings.TrimSpace(line[i+1:])
			}
			if e.Name == "" {
				e.Name = attr(line, "tvg-name")
			}
			cur = &e
		case line == "" || strings.HasPrefix(line, "#"):
		default:
			if cur != nil {
				cur.URL = line
				pl.Entries = append(pl.Entries, *cur)
				cur = nil
			}
		}
	}
	return pl, sc.Err()
}

// lastComma: the comma before the name (outside quoted attributes).
func lastComma(line string) int {
	in := false
	at := -1
	for i, c := range line {
		switch c {
		case '"':
			in = !in
		case ',':
			if !in {
				at = i
				return at
			}
		}
	}
	return at
}

func attr(line, name string) string {
	i := strings.Index(line, name+`="`)
	if i < 0 {
		return ""
	}
	rest := line[i+len(name)+2:]
	if j := strings.IndexByte(rest, '"'); j >= 0 {
		return rest[:j]
	}
	return ""
}

// ParseXMLTV reads the programmes for the channels in ids (tvg-id → channel id) between
// from and to, streaming through the file (guides can be large).
func ParseXMLTV(r io.Reader, ids map[string]string, from, to time.Time) ([]Program, error) {
	dec := xml.NewDecoder(r)
	dec.Strict = false
	var out []Program
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "programme" {
			continue
		}
		var p struct {
			Channel string `xml:"channel,attr"`
			Start   string `xml:"start,attr"`
			Stop    string `xml:"stop,attr"`
			Title   string `xml:"title"`
			Sub     string `xml:"sub-title"`
			Desc    string `xml:"desc"`
			Icon    struct {
				Src string `xml:"src,attr"`
			} `xml:"icon"`
		}
		if err := dec.DecodeElement(&p, &se); err != nil {
			continue
		}
		chID, ok := ids[p.Channel]
		if !ok {
			continue
		}
		start, e1 := xmltvTime(p.Start)
		end, e2 := xmltvTime(p.Stop)
		if e1 != nil || e2 != nil || !end.After(from) || !start.Before(to) {
			continue
		}
		out = append(out, Program{ID: chID + ":" + start.Format("20060102150405"), ChannelID: chID, Title: p.Title,
			Episode: p.Sub, Summary: p.Desc, Image: p.Icon.Src, Start: start, End: end})
	}
}

// xmltvTime: "20261207153000 +0000".
func xmltvTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if len(s) >= 20 {
		return time.Parse("20060102150405 -0700", s[:20])
	}
	return time.Parse("20060102150405", s[:min(14, len(s))])
}

// FreeTVSkip keeps only streams served by official free-TV distributors and broadcasters'
// own servers. The open list Free TV comes from also carries unofficial re-streams of
// cable channels from random servers; those are left out, as are redirectors for services
// that ask people to use their own apps (Pluto TV, Tubi, Samsung TV Plus).
func FreeTVSkip(u string) bool {
	h := strings.ToLower(hostOf(u))
	for _, ok := range officialHosts {
		if h == ok || strings.HasSuffix(h, "."+ok) {
			return false
		}
	}
	return true
}

// officialHosts: who runs the official free channels (Amagi, Wurl, Publica distribute
// networks' own free channels), broadcasters' and news networks' own servers, and US
// public-access TV.
var officialHosts = []string{
	"amagi.tv", "wurl.tv", "wurl.com", "getpublica.com", "uplynk.com",
	"abcnews-livestreams.akamaized.net", "cbsnews.com", "cbsnstream.cbsnews.com", "nbcnews.com", "bloomberg.com",
	"pbs.org", "nasa.gov", "turner.com", "warnermediacdn.com", "foxnews.com", "scrippsnews.com",
	"accuweather.com", "redbull.com", "dw.com", "france24.com", "nhk.or.jp", "cbc.ca", "telvue.com",
}

// cleanName: "ABC News Live 1 (1080p) [Geo-blocked]" → "ABC News Live 1".
func cleanName(n string) string {
	for {
		t := strings.TrimSpace(n)
		switch {
		case strings.HasSuffix(t, "]") && strings.LastIndex(t, " [") > 0:
			n = t[:strings.LastIndex(t, " [")]
		case strings.HasSuffix(t, "p)") && strings.LastIndex(t, " (") > 0:
			n = t[:strings.LastIndex(t, " (")]
		default:
			return t
		}
	}
}
