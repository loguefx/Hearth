package jellyfin

// Intro/recap/credits markers and the next episode, for "Skip intro" and "Up next".

import (
	"context"
	"net/url"
	"regexp"
	"sort"
)

// Skip is a stretch the viewer can jump over (an intro or a recap).
type Skip struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Label string  `json:"label"` // "Skip intro"
}

// Markers for one episode or movie. Credits is 0 when unknown.
type Markers struct {
	Skips   []Skip  `json:"skips"`
	Credits float64 `json:"credits"`
}

type chapter struct {
	Name  string `json:"Name"`
	Start int64  `json:"StartPositionTicks"`
}

var (
	introName   = regexp.MustCompile(`(?i)^\s*(intro|opening|op|opening (credits|theme)|title sequence)\s*$|\bintro\b`)
	recapName   = regexp.MustCompile(`(?i)\b(recap|previously)\b`)
	creditsName = regexp.MustCompile(`(?i)\b(credits|ending|outro|end credits)\b|^\s*ed\s*$`)
)

// markersFromChapters reads chapter names: "Intro"/"Opening" and "Recap" become skips that
// end where the next chapter starts; "Credits"/"Ending" marks where up-next can appear.
func markersFromChapters(chs []chapter, dur float64) Markers {
	var m Markers
	sort.Slice(chs, func(i, j int) bool { return chs[i].Start < chs[j].Start })
	for i, c := range chs {
		start := float64(c.Start) / ticksPerSecond
		end := dur
		if i+1 < len(chs) {
			end = float64(chs[i+1].Start) / ticksPerSecond
		}
		switch {
		case creditsName.MatchString(c.Name) && start > dur/2: // "Opening credits" is an intro
			if m.Credits == 0 {
				m.Credits = start
			}
		case recapName.MatchString(c.Name):
			m.Skips = append(m.Skips, Skip{start, end, "Skip recap"})
		case introName.MatchString(c.Name):
			if end-start < 300 { // an "intro" chapter longer than 5 min is something else
				m.Skips = append(m.Skips, Skip{start, end, "Skip intro"})
			}
		}
	}
	return m
}

// Markers for item id: Jellyfin's media segments (intro-skipper plugin or the server's own
// detection) when present, else chapter names.
func (c *Client) Markers(ctx context.Context, id string, dur float64) Markers {
	var seg struct {
		Items []struct {
			Type  string `json:"Type"`
			Start int64  `json:"StartTicks"`
			End   int64  `json:"EndTicks"`
		}
	}
	var m Markers
	if err := c.do(ctx, "GET", "/MediaSegments/"+url.PathEscape(id), nil, &seg); err == nil {
		for _, s := range seg.Items {
			a, b := float64(s.Start)/ticksPerSecond, float64(s.End)/ticksPerSecond
			switch s.Type {
			case "Intro":
				m.Skips = append(m.Skips, Skip{a, b, "Skip intro"})
			case "Recap":
				m.Skips = append(m.Skips, Skip{a, b, "Skip recap"})
			case "Outro":
				if m.Credits == 0 {
					m.Credits = a
				}
			}
		}
	}
	if len(m.Skips) > 0 || m.Credits > 0 {
		return m
	}
	var it struct{ Chapters []chapter }
	if err := c.do(ctx, "GET", "/Users/"+c.uid()+"/Items/"+url.PathEscape(id)+"?Fields=Chapters", nil, &it); err == nil {
		return markersFromChapters(it.Chapters, dur)
	}
	return m
}

// NextEpisode is the episode after it in its show (across seasons), or false.
func (c *Client) NextEpisode(ctx context.Context, it Item) (Item, bool) {
	if it.Type != "Episode" || it.SeriesID == "" {
		return Item{}, false
	}
	var r struct{ Items []Item }
	q := "/Shows/" + url.PathEscape(it.SeriesID) + "/Episodes?UserId=" + c.uid() + "&StartItemId=" + url.QueryEscape(it.ID) + "&Limit=2" + fields
	if err := c.do(ctx, "GET", q, nil, &r); err != nil || len(r.Items) < 2 || r.Items[0].ID != it.ID {
		return Item{}, false
	}
	return r.Items[1], true
}
