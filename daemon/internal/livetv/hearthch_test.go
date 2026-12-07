package livetv

import (
	"testing"
	"time"

	"hearth/internal/jellyfin"
)

func TestSchedule(t *testing.T) {
	min := int64(time.Minute / 100) // ticks
	items := []jellyfin.Item{{ID: "a", RunTimeTicks: 30 * min}, {ID: "b", RunTimeTicks: 20 * min}, {ID: "c", RunTimeTicks: 10 * min}}
	epoch := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	total := time.Hour
	// 3 cycles and 35 minutes in: the second item, 5 minutes in.
	at := epoch.Add(3*time.Hour + 35*time.Minute)
	s := Schedule(items, total, epoch, at, at.Add(time.Second))
	if len(s) != 1 || s[0].Item.ID != "b" || at.Sub(s[0].Start) != 5*time.Minute {
		t.Fatalf("%+v", s)
	}
	// A guide hour from :50 covers c, a, b.
	g := Schedule(items, total, epoch, epoch.Add(50*time.Minute), epoch.Add(110*time.Minute))
	if len(g) != 3 || g[0].Item.ID != "c" || g[1].Item.ID != "a" || g[2].Item.ID != "b" {
		t.Fatalf("%+v", g)
	}
	// Before the epoch still works (a TV with an early clock).
	if s := Schedule(items, total, epoch, epoch.Add(-10*time.Minute), epoch.Add(-9*time.Minute)); len(s) != 1 || s[0].Item.ID != "c" {
		t.Fatalf("%+v", s)
	}
}

func TestOrderShuffleIsTheSameEverywhere(t *testing.T) {
	mk := func() []jellyfin.Item {
		var l []jellyfin.Item
		for _, id := range []string{"a", "b", "c", "d", "e", "f"} {
			l = append(l, jellyfin.Item{ID: id, Name: id})
		}
		return l
	}
	x, y := mk(), mk()
	Order(x, true, "chan1")
	Order(y, true, "chan1")
	for i := range x {
		if x[i].ID != y[i].ID {
			t.Fatal("shuffles differ")
		}
	}
}
