package livetv

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"hearth/internal/jellyfin"
)

// Manager gathers the sources: HDHomeRun tuners (found on the network or added by address)
// and Jellyfin's Live TV when it's signed in and has channels.
type Manager struct {
	Log      *slog.Logger
	Jellyfin *jellyfin.Client
	Tuners   func() []string // addresses added in Settings
	Rec      *Recorder
	// Hearth: Hearth Channels (the Jellyfin library as channels); nil = none.
	Hearth *HearthChannels
	// Lists: channel lists (Free TV and your own M3U playlists), from Settings.
	Lists func() []*M3U

	mu         sync.Mutex
	hd         map[string]*HDHomeRun
	found      []string
	discovered time.Time
}

// Recording is a recording set or made, from either source.
type Recording struct {
	ID          string    `json:"id"`
	ProgramID   string    `json:"programId"`
	ChannelID   string    `json:"channelId"`
	ChannelName string    `json:"channelName"`
	Title       string    `json:"title"`
	Episode     string    `json:"episode,omitempty"`
	Start       time.Time `json:"start"`
	End         time.Time `json:"end"`
	State       string    `json:"state"` // scheduled | recording | done | failed
	Where       string    `json:"where"` // "This TV" | "Jellyfin"
	Error       string    `json:"error,omitempty"`
	Path        string    `json:"-"`
}

func (m *Manager) tuner(base string) *HDHomeRun {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hd == nil {
		m.hd = map[string]*HDHomeRun{}
	}
	if h := m.hd[base]; h != nil {
		return h
	}
	h := NewHDHomeRun(base)
	m.hd[base] = h
	return h
}

// Sources lists what has channels now (tuners are looked for at most every 5 minutes).
func (m *Manager) Sources(ctx context.Context) []Source {
	m.mu.Lock()
	stale := time.Since(m.discovered) > 5*time.Minute
	m.mu.Unlock()
	if stale {
		f := Discover(ctx, 1200*time.Millisecond)
		m.mu.Lock()
		m.found, m.discovered = f, time.Now()
		m.mu.Unlock()
	}
	m.mu.Lock()
	addrs := append([]string(nil), m.found...)
	m.mu.Unlock()
	if m.Tuners != nil {
		addrs = append(addrs, m.Tuners()...)
	}
	var out []Source
	seen := map[string]bool{}
	for _, a := range addrs {
		h := m.tuner(a)
		d, err := h.Device(ctx)
		if err != nil || seen[d.ID] {
			continue
		}
		seen[d.ID] = true
		out = append(out, h)
	}
	if m.Jellyfin != nil && m.Jellyfin.Connected() {
		out = append(out, Jellyfin{m.Jellyfin})
		if m.Hearth != nil && len(m.Hearth.Defs()) > 0 {
			out = append(out, m.Hearth)
		}
	}
	if m.Lists != nil {
		for _, l := range m.Lists() {
			out = append(out, l)
		}
	}
	return out
}

// Guide is every source's channels and programmes between from and to.
func (m *Manager) Guide(ctx context.Context, from, to time.Time) ([]Channel, []Program, []string) {
	var (
		mu    sync.Mutex
		chs   []Channel
		progs []Program
		errs  []string
		wg    sync.WaitGroup
	)
	for _, s := range m.Sources(ctx) {
		wg.Add(1)
		go func(s Source) {
			defer wg.Done()
			c, err := s.Channels(ctx)
			var p []Program
			if err == nil && len(c) > 0 {
				p, err = s.Guide(ctx, from, to)
			}
			mu.Lock()
			defer mu.Unlock()
			chs, progs = append(chs, c...), append(progs, p...)
			if err != nil {
				errs = append(errs, s.Name()+": "+err.Error())
			}
		}(s)
	}
	wg.Wait()
	SortChannels(chs)
	if m.Rec != nil {
		set := m.Rec.Set()
		for i := range progs {
			if set[progs[i].ID] {
				progs[i].Recording = true
			}
		}
	}
	return chs, progs, errs
}

func (m *Manager) source(ctx context.Context, id string) (Source, error) {
	if strings.HasPrefix(id, "m3u:") { // a channel list: m3u:<list>:<channel>
		parts := strings.SplitN(id, ":", 3)
		if m.Lists != nil && len(parts) == 3 {
			for _, l := range m.Lists() {
				if l.ID == parts[1] {
					return l, nil
				}
			}
		}
		return nil, errors.New("that channel list isn't set up any more")
	}
	for _, s := range m.Sources(ctx) {
		if _, isList := s.(*M3U); isList {
			continue
		}
		if strings.HasPrefix(id, hcPrefix) != (s.Name() == "Hearth Channels") {
			continue
		}
		if strings.HasPrefix(id, hcPrefix) {
			return s, nil
		}
		if strings.HasPrefix(id, "jf:") == (s.Name() == "Jellyfin") {
			if h, ok := s.(*HDHomeRun); ok {
				d, _ := h.Device(ctx)
				if !strings.HasPrefix(id, "hd:"+d.ID+":") {
					continue
				}
			}
			return s, nil
		}
	}
	return nil, errors.New("that channel's tuner isn't available")
}

// Channel finds a channel by id.
func (m *Manager) Channel(ctx context.Context, id string) (Channel, Source, error) {
	s, err := m.source(ctx, id)
	if err != nil {
		return Channel{}, nil, err
	}
	chs, err := s.Channels(ctx)
	if err != nil {
		return Channel{}, nil, err
	}
	for _, c := range chs {
		if c.ID == id {
			return c, s, nil
		}
	}
	return Channel{}, nil, errors.New("no such channel")
}

// Play opens a channel: the URL to play, and what to call when it stops.
func (m *Manager) Play(ctx context.Context, id string) (Channel, string, func(), error) {
	c, s, err := m.Channel(ctx, id)
	if err != nil {
		return c, "", nil, err
	}
	u, done, err := s.Stream(ctx, c)
	return c, u, done, err
}

// Record sets a recording: Jellyfin's records on the server, a tuner's on this TV.
func (m *Manager) Record(ctx context.Context, p Program) error {
	if strings.HasPrefix(p.ID, "jf:") {
		return m.Jellyfin.Record(ctx, strings.TrimPrefix(p.ID, "jf:"))
	}
	c, _, err := m.Channel(ctx, p.ChannelID)
	if err != nil {
		return err
	}
	return m.Rec.Add(Recording{ID: p.ID, ProgramID: p.ID, ChannelID: c.ID, ChannelName: c.Number + " " + c.Name,
		Title: p.Title, Episode: p.Episode, Start: p.Start, End: p.End, State: "scheduled", Where: "This TV"})
}

// Recordings lists both kinds, soonest first.
func (m *Manager) Recordings(ctx context.Context) []Recording {
	out := m.Rec.List()
	if m.Jellyfin != nil && m.Jellyfin.Connected() {
		if ts, err := m.Jellyfin.Timers(ctx); err == nil {
			for _, t := range ts {
				st := map[string]string{"InProgress": "recording", "Completed": "done", "Cancelled": "failed", "ConflictedNotOk": "failed", "Error": "failed"}[t.Status]
				if st == "" {
					st = "scheduled"
				}
				out = append(out, Recording{ID: "jf-timer:" + t.ID, ProgramID: "jf:" + t.ProgramID, ChannelID: "jf:" + t.ChannelID,
					ChannelName: t.ChannelName, Title: t.Name, Start: t.Start, End: t.End, State: st, Where: "Jellyfin"})
			}
		}
	}
	sortRecordings(out)
	return out
}

// Cancel removes a recording that hasn't finished (one on this TV stops if it's going).
func (m *Manager) Cancel(ctx context.Context, id string) error {
	if t, ok := strings.CutPrefix(id, "jf-timer:"); ok {
		return m.Jellyfin.CancelTimer(ctx, t)
	}
	return m.Rec.Cancel(id)
}
