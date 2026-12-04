package api

// The pause screen: what the player shows about a Jellyfin film or episode while paused,
// including the cast with their photos.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"hearth/internal/jellyfin"
	"hearth/internal/player"
)

func (s *Server) pauseInfo(it jellyfin.Item) *player.Info {
	info := &player.Info{Title: it.Name, Overview: it.Overview}
	var meta []string
	if it.Type == "Episode" {
		info.Title = it.SeriesName
		info.Subtitle = fmt.Sprintf("S%d E%d · %s", it.SeasonNumber, it.EpisodeNumber, it.Name)
	} else if it.ProductionYear > 0 {
		meta = append(meta, strconv.Itoa(it.ProductionYear))
	}
	if it.OfficialRating != "" {
		meta = append(meta, it.OfficialRating)
	}
	if it.CommunityRating > 0 {
		meta = append(meta, fmt.Sprintf("★ %.1f", it.CommunityRating))
	}
	info.Meta = strings.Join(meta, " · ")

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	cast := s.Jellyfin.Cast(ctx, it, 6)
	cancel()
	dir := s.Player.RunDir()
	// Photos from the previous title aren't needed any more.
	old, _ := filepath.Glob(filepath.Join(dir, "cast-*.bgra"))
	for _, f := range old {
		os.Remove(f)
	}
	type photo struct {
		person jellyfin.Person
		base   string
	}
	var photos []photo
	for i, p := range cast {
		c := player.Cast{Name: p.Name, Role: p.Role}
		if p.ImageTag != "" {
			c.Face = filepath.Join(dir, fmt.Sprintf("cast-%s-%d", it.ID, i))
			photos = append(photos, photo{p, c.Face})
		}
		info.Cast = append(info.Cast, c)
	}
	// Download and round the photos while the video starts (the overlay shows whichever
	// are ready when you pause).
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		for _, ph := range photos {
			img, err := s.Jellyfin.Image(ctx, ph.person.ID, "Primary", ph.person.ImageTag, 400)
			if err != nil {
				continue
			}
			for _, size := range []int{120, 240} {
				_ = player.WriteFace(fmt.Sprintf("%s-%d.bgra", ph.base, size), img, size)
			}
		}
	}()
	return info
}
