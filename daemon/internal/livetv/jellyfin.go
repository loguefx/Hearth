package livetv

import (
	"context"
	"net/url"
	"strings"
	"time"

	"hearth/internal/jellyfin"
)

// Jellyfin's Live TV as a source. Channel and programme ids are prefixed "jf:".
type Jellyfin struct{ C *jellyfin.Client }

func (j Jellyfin) Name() string { return "Jellyfin" }

func (j Jellyfin) Channels(ctx context.Context) ([]Channel, error) {
	chs, err := j.C.LiveChannels(ctx)
	var out []Channel
	for _, c := range chs {
		ch := Channel{ID: "jf:" + c.ID, Number: c.Number, Name: c.Name, Source: "Jellyfin"}
		if tag := c.ImageTags["Primary"]; tag != "" {
			ch.Logo = "/api/jellyfin/image?" + url.Values{"id": {c.ID}, "type": {"Primary"}, "tag": {tag}}.Encode()
		}
		out = append(out, ch)
	}
	return out, err
}

func (j Jellyfin) Guide(ctx context.Context, from, to time.Time) ([]Program, error) {
	ps, err := j.C.LivePrograms(ctx, from, to)
	var out []Program
	for _, p := range ps {
		out = append(out, Program{ID: "jf:" + p.ID, ChannelID: "jf:" + p.ChannelID, Title: p.Name, Episode: p.Episode,
			Summary: p.Overview, Start: p.Start, End: p.End, Recording: p.TimerID != ""})
	}
	return out, err
}

func (j Jellyfin) Stream(ctx context.Context, ch Channel) (string, func(), error) {
	u, live, err := j.C.LiveOpen(ctx, strings.TrimPrefix(ch.ID, "jf:"))
	if err != nil {
		return "", nil, err
	}
	return u, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = j.C.LiveClose(ctx, live) // frees the server's tuner
	}, nil
}
