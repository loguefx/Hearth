package api

// Power use: how long the TV box was on, resting (instant-on standby) and in deep sleep
// (PCs), per day for two weeks. Measured by the clock, not a power meter: Hearth can't
// read energy counters (they need root on PCs; the Raspberry Pi has none).

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type powerDay struct {
	On     float64 `json:"on"`     // seconds
	Asleep float64 `json:"asleep"` // standby, screen off
	Deep   float64 `json:"deep"`   // suspended (PCs)
}

type powerLog struct {
	mu   sync.Mutex
	Days map[string]*powerDay `json:"days"`
}

func (s *Server) powerPath() string { return filepath.Join(s.DataDir, "power.json") }

// RunPowerLog adds up time on / asleep / in deep sleep. The wall clock keeps running while
// the PC is suspended (the process clock doesn't), so a long gap while resting is deep sleep.
func (s *Server) RunPowerLog(ctx context.Context) {
	pl := &s.pwr
	pl.mu.Lock()
	if b, err := os.ReadFile(s.powerPath()); err == nil {
		_ = json.Unmarshal(b, pl)
	}
	if pl.Days == nil {
		pl.Days = map[string]*powerDay{}
	}
	pl.mu.Unlock()
	last := time.Now().Round(0)
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	n := 0
	for {
		select {
		case <-ctx.Done():
			s.savePower()
			return
		case <-t.C:
		}
		now := time.Now().Round(0)
		gap := now.Sub(last).Seconds()
		last = now
		if gap <= 0 || gap > 3*24*3600 {
			continue // the clock was set
		}
		asleep := s.Standby()
		pl.mu.Lock()
		day := now.Format("2006-01-02")
		d := pl.Days[day]
		if d == nil {
			d = &powerDay{}
			pl.Days[day] = d
			for k := range pl.Days { // keep two weeks
				if t, err := time.Parse("2006-01-02", k); err == nil && now.Sub(t) > 15*24*time.Hour {
					delete(pl.Days, k)
				}
			}
		}
		switch {
		case asleep && gap > 90:
			d.Asleep += 30
			d.Deep += gap - 30
		case asleep:
			d.Asleep += gap
		default:
			d.On += min(gap, 90)
		}
		pl.mu.Unlock()
		if n++; n%20 == 0 {
			s.savePower()
		}
	}
}

func (s *Server) savePower() {
	s.pwr.mu.Lock()
	b, _ := json.Marshal(&s.pwr)
	s.pwr.mu.Unlock()
	_ = writeFileAtomic(s.powerPath(), b)
}

func (s *Server) power7(w http.ResponseWriter, r *http.Request) {
	s.pwr.mu.Lock()
	var week powerDay
	type dayOut struct {
		Day string `json:"day"`
		powerDay
	}
	var days []dayOut
	for k, d := range s.pwr.Days {
		if t, err := time.Parse("2006-01-02", k); err == nil && time.Since(t) < 7*24*time.Hour {
			week.On += d.On
			week.Asleep += d.Asleep
			week.Deep += d.Deep
			days = append(days, dayOut{k, *d})
		}
	}
	s.pwr.mu.Unlock()
	sort.Slice(days, func(i, j int) bool { return days[i].Day < days[j].Day })
	h := func(sec float64) float64 { return float64(int(sec/360)) / 10 }
	writeJSON(w, map[string]any{
		"week":      map[string]float64{"on": h(week.On), "asleep": h(week.Asleep), "deep": h(week.Deep)},
		"days":      days,
		"deepSleep": CanDeepSleep(),
	})
}
