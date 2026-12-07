package livetv

// Hearth Channels: the Jellyfin library as always-on channels ("Sitcoms 24/7"). A channel
// is a rule (some series, a genre, all films, everything); its schedule is the matching
// videos back to back, repeating from the channel's start time. Everything follows from
// the clock, so every TV agrees on what's on, and tuning in starts the current programme
// at the right minute.

import (
	"context"
	"errors"
	"hash/fnv"
	"math/rand"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"hearth/internal/config"
	"hearth/internal/jellyfin"
)

// Slot is one programme on a Hearth Channel.
type Slot struct {
	Item  jellyfin.Item
	Start time.Time
	End   time.Time
}

// HearthChannels is the Live TV source for Hearth Channels.
type HearthChannels struct {
	C    *jellyfin.Client
	Defs func() []config.ChannelDef

	mu    sync.Mutex
	cache map[string]chItems // by channel id
}

type chItems struct {
	items []jellyfin.Item
	total time.Duration
	at    time.Time
	sig   string // the rule it was made for
}

func (h *HearthChannels) Name() string { return "Hearth Channels" }

const hcPrefix = "hc:"

func (h *HearthChannels) Channels(ctx context.Context) ([]Channel, error) {
	var out []Channel
	for _, d := range h.Defs() {
		out = append(out, Channel{ID: hcPrefix + d.ID, Number: d.Number, Name: d.Name, HD: true, Source: "Hearth Channels"})
	}
	return out, nil
}

func (h *HearthChannels) def(id string) (config.ChannelDef, bool) {
	for _, d := range h.Defs() {
		if hcPrefix+d.ID == id || d.ID == id {
			return d, true
		}
	}
	return config.ChannelDef{}, false
}

// items: what the channel plays, in its order (cached for 6 hours).
func (h *HearthChannels) items(ctx context.Context, d config.ChannelDef) (chItems, error) {
	sig := d.Kind + "|" + strings.Join(d.Values, ",") + "|" + boolStr(d.Shuffle)
	h.mu.Lock()
	c, ok := h.cache[d.ID]
	h.mu.Unlock()
	if ok && c.sig == sig && time.Since(c.at) < 6*time.Hour {
		return c, nil
	}
	var all []jellyfin.Item
	add := func(q url.Values) error {
		items, err := h.C.Query(ctx, q)
		all = append(all, items...)
		return err
	}
	var err error
	switch d.Kind {
	case "series":
		for _, sid := range d.Values {
			if err = add(url.Values{"ParentId": {sid}, "IncludeItemTypes": {"Episode"}}); err != nil {
				break
			}
		}
	case "genre":
		err = add(url.Values{"Genres": {strings.Join(d.Values, "|")}, "IncludeItemTypes": {"Episode,Movie"}})
		if err == nil { // episodes take their genre from the series: add those series' episodes
			series, _ := h.C.Query(ctx, url.Values{"Genres": {strings.Join(d.Values, "|")}, "IncludeItemTypes": {"Series"}})
			for _, s := range series {
				_ = add(url.Values{"ParentId": {s.ID}, "IncludeItemTypes": {"Episode"}})
			}
		}
	case "movies":
		err = add(url.Values{"IncludeItemTypes": {"Movie"}})
	default:
		err = add(url.Values{"IncludeItemTypes": {"Episode,Movie"}})
	}
	if err != nil && len(all) == 0 {
		return chItems{}, err
	}
	seen := map[string]bool{}
	var list []jellyfin.Item
	for _, it := range all {
		if it.RunTimeTicks > 0 && !seen[it.ID] {
			seen[it.ID] = true
			list = append(list, it)
		}
	}
	if len(list) == 0 {
		return chItems{}, errors.New("nothing in the library matches this channel")
	}
	Order(list, d.Shuffle, d.ID)
	c = chItems{items: list, at: time.Now(), sig: sig}
	for _, it := range list {
		c.total += time.Duration(it.RunTimeTicks) * 100
	}
	h.mu.Lock()
	if h.cache == nil {
		h.cache = map[string]chItems{}
	}
	h.cache[d.ID] = c
	h.mu.Unlock()
	return c, nil
}

func boolStr(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// Order puts a channel's videos in its order: series in episode order (shows alternate in
// the order given), films by name; or shuffled, the same way on every TV (seeded by the
// channel).
func Order(list []jellyfin.Item, shuffle bool, seed string) {
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.SeriesName != b.SeriesName {
			return a.SeriesName+a.Name < b.SeriesName+b.Name
		}
		if a.SeasonNumber != b.SeasonNumber {
			return a.SeasonNumber < b.SeasonNumber
		}
		if a.EpisodeNumber != b.EpisodeNumber {
			return a.EpisodeNumber < b.EpisodeNumber
		}
		return a.Name < b.Name
	})
	if shuffle {
		f := fnv.New64a()
		f.Write([]byte(seed))
		r := rand.New(rand.NewSource(int64(f.Sum64())))
		r.Shuffle(len(list), func(i, j int) { list[i], list[j] = list[j], list[i] })
	}
}

// Schedule lists the programmes overlapping [from, to) on a channel.
func Schedule(items []jellyfin.Item, total time.Duration, epoch, from, to time.Time) []Slot {
	if total <= 0 || len(items) == 0 {
		return nil
	}
	cycles := from.Sub(epoch) / total
	if from.Before(epoch) {
		cycles--
	}
	t := epoch.Add(cycles * total)
	var out []Slot
	for i := 0; t.Before(to); i = (i + 1) % len(items) {
		d := time.Duration(items[i].RunTimeTicks) * 100
		if end := t.Add(d); end.After(from) {
			out = append(out, Slot{Item: items[i], Start: t, End: end})
		}
		t = t.Add(d)
		if len(out) > 2000 {
			break
		}
	}
	return out
}

// Now is what's on a channel at t (and how far into it).
func (h *HearthChannels) Now(ctx context.Context, id string, t time.Time) (Slot, config.ChannelDef, error) {
	d, ok := h.def(id)
	if !ok {
		return Slot{}, d, errors.New("no such channel")
	}
	c, err := h.items(ctx, d)
	if err != nil {
		return Slot{}, d, err
	}
	s := Schedule(c.items, c.total, time.Unix(d.Epoch, 0), t, t.Add(time.Second))
	if len(s) == 0 {
		return Slot{}, d, errors.New("nothing on")
	}
	return s[0], d, nil
}

func (h *HearthChannels) Guide(ctx context.Context, from, to time.Time) ([]Program, error) {
	var out []Program
	for _, d := range h.Defs() {
		c, err := h.items(ctx, d)
		if err != nil {
			continue
		}
		for _, s := range Schedule(c.items, c.total, time.Unix(d.Epoch, 0), from, to) {
			p := Program{ID: hcPrefix + d.ID + ":" + s.Start.Format("20060102150405"), ChannelID: hcPrefix + d.ID,
				Title: s.Item.Name, Start: s.Start, End: s.End, Summary: s.Item.Overview}
			if s.Item.SeriesName != "" {
				p.Title, p.Episode = s.Item.SeriesName, s.Item.Name
			}
			out = append(out, p)
		}
	}
	return out, nil
}

// Stream isn't used: a Hearth Channel plays its programmes one after another (see Now).
func (h *HearthChannels) Stream(ctx context.Context, ch Channel) (string, func(), error) {
	return "", nil, errors.New("Hearth Channels play through Hearth's player")
}
