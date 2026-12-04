// Package livetv: channels, a programme guide and recordings, from HDHomeRun antenna tuners
// on the network and from Jellyfin's Live TV.
package livetv

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Channel struct {
	ID     string `json:"id"` // "hd:<device>:<number>" or "jf:<item id>"
	Number string `json:"number"`
	Name   string `json:"name"`
	Logo   string `json:"logo,omitempty"`
	HD     bool   `json:"hd,omitempty"`
	Source string `json:"source"` // "HDHomeRun" | "Jellyfin"
}

type Program struct {
	ID        string    `json:"id"`
	ChannelID string    `json:"channelId"`
	Title     string    `json:"title"`
	Episode   string    `json:"episode,omitempty"`
	Summary   string    `json:"summary,omitempty"`
	Image     string    `json:"image,omitempty"`
	Start     time.Time `json:"start"`
	End       time.Time `json:"end"`
	Recording bool      `json:"recording,omitempty"` // a recording is set for it
}

// Source is one place channels come from.
type Source interface {
	Name() string
	Channels(ctx context.Context) ([]Channel, error)
	// Guide lists programmes overlapping [from, to) for the source's channels.
	Guide(ctx context.Context, from, to time.Time) ([]Program, error)
	// Stream is what to play for a channel, and what to call when playback ends.
	Stream(ctx context.Context, ch Channel) (url string, done func(), err error)
}

// SortChannels orders by channel number (2.1 < 4 < 11.3), then name.
func SortChannels(chs []Channel) {
	key := func(n string) (float64, bool) {
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil
	}
	sort.SliceStable(chs, func(i, j int) bool {
		a, aok := key(chs[i].Number)
		b, bok := key(chs[j].Number)
		if aok && bok && a != b {
			return a < b
		}
		if aok != bok {
			return aok
		}
		return strings.ToLower(chs[i].Name) < strings.ToLower(chs[j].Name)
	})
}
