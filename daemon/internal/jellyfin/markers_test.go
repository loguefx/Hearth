package jellyfin

import "testing"

func TestMarkersFromChapters(t *testing.T) {
	s := func(sec float64) int64 { return int64(sec * ticksPerSecond) }
	m := markersFromChapters([]chapter{
		{"Episode", s(20)}, {"Intro", s(0)}, {"Credits", s(75)},
	}, 90)
	if len(m.Skips) != 1 || m.Skips[0] != (Skip{0, 20, "Skip intro"}) || m.Credits != 75 {
		t.Fatalf("got %+v", m)
	}
	m = markersFromChapters([]chapter{{"Previously on", 0}, {"Opening", s(60)}, {"Part 1", s(150)}, {"Chapter 9", s(1200)}, {"End Credits", s(1300)}}, 1400)
	if len(m.Skips) != 2 || m.Skips[0].Label != "Skip recap" || m.Skips[1] != (Skip{60, 150, "Skip intro"}) || m.Credits != 1300 {
		t.Fatalf("got %+v", m)
	}
	// "Credits" in the first half isn't the end credits; numbered chapters mean nothing.
	m = markersFromChapters([]chapter{{"Opening credits", 0}, {"Chapter 2", s(100)}}, 1400)
	if m.Credits != 0 || len(m.Skips) != 1 {
		t.Fatalf("got %+v", m)
	}
}
