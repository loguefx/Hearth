package input

import (
	"slices"
	"testing"
	"time"
)

func TestGamepad(t *testing.T) {
	g := &Gamepad{XMin: -32768, XMax: 32767, YMin: -32768, YMax: 32767}
	t0 := time.Unix(0, 0)
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }

	if a := g.Feed(evKey, btnSouth, 1, at(0)); !slices.Equal(a, []string{"ok"}) {
		t.Fatalf("A: %v", a)
	}
	if a := g.Feed(evKey, btnSouth, 0, at(10)); len(a) != 0 {
		t.Fatalf("A release: %v", a)
	}
	if a := g.Feed(evKey, btnMode, 1, at(20)); !slices.Equal(a, []string{"home"}) {
		t.Fatalf("guide: %v", a)
	}
	// Hat D-pad: moves at once, repeats when held, stops on release.
	if a := g.Feed(evAbs, absHat0X, 1, at(100)); !slices.Equal(a, []string{"right"}) {
		t.Fatalf("hat: %v", a)
	}
	var reps []int
	for ms := 120; ms <= 2100; ms += 20 {
		if g.Tick(at(ms)) == "right" {
			reps = append(reps, ms)
		}
	}
	if len(reps) < 15 || reps[0] < 500 {
		t.Fatalf("repeats %v", reps)
	}
	g.Feed(evAbs, absHat0X, 0, at(2200))
	if g.Tick(at(3000)) != "" {
		t.Fatal("still repeating after release")
	}
	// Stick: small wobble does nothing; a real push moves.
	if a := g.Feed(evAbs, absY, -9000, at(3100)); len(a) != 0 {
		t.Fatalf("wobble: %v", a)
	}
	if a := g.Feed(evAbs, absY, -30000, at(3200)); !slices.Equal(a, []string{"up"}) {
		t.Fatalf("stick up: %v", a)
	}
	// 0..255 sticks (older pads) centre on 128.
	h := &Gamepad{XMin: 0, XMax: 255, YMin: 0, YMax: 255}
	if a := h.Feed(evAbs, absX, 140, at(0)); len(a) != 0 {
		t.Fatalf("centre: %v", a)
	}
	if a := h.Feed(evAbs, absX, 250, at(10)); !slices.Equal(a, []string{"right"}) {
		t.Fatalf("0..255 right: %v", a)
	}
}
