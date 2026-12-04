package api

import (
	"testing"
	"time"

	"hearth/internal/tmdb"
)

func epi(season, n int, date string) *tmdb.Episode {
	return &tmdb.Episode{Season: season, Number: n, AirDate: date}
}

func TestClassify(t *testing.T) {
	now := time.Date(2026, 12, 4, 20, 0, 0, 0, time.UTC) // a Friday
	watched := now.AddDate(0, 0, -10)
	cases := []struct {
		name string
		show tmdb.Show
		want string
	}{
		{"new episode", tmdb.Show{Last: epi(2, 5, "2026-12-02")}, "new-episode|New episode|S2 E5"},
		{"new season", tmdb.Show{Last: epi(3, 1, "2026-12-04")}, "new-season|Season 3 is here|S3 E1"},
		{"old episode", tmdb.Show{Last: epi(2, 4, "2026-11-20")}, ""},
		{"tomorrow", tmdb.Show{Last: epi(2, 4, "2026-11-20"), Next: epi(2, 5, "2026-12-05")}, "upcoming|Tomorrow|S2 E5"},
		{"weekday", tmdb.Show{Next: epi(4, 1, "2026-12-08")}, "upcoming|Tuesday · new season|S4 E1"},
		{"too far", tmdb.Show{Next: epi(4, 1, "2027-01-08")}, ""},
	}
	for _, c := range cases {
		kind, label, ep, _, ok := classify(&c.show, watched, now)
		got := ""
		if ok {
			got = kind + "|" + label + "|" + ep
		}
		if got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
	// Watched after it aired: nothing new.
	if _, _, _, _, ok := classify(&tmdb.Show{Last: epi(2, 5, "2026-12-02")}, now.AddDate(0, 0, -1), now); ok {
		t.Error("already watched episode reported as new")
	}
	if !sameName("Severance", "severance") || !sameName("Grey's Anatomy", "Greys Anatomy") || sameName("Severance", "Severance Pay") {
		t.Error("sameName")
	}
	if !episodic.MatchString("S2 · E5 · Hello") || episodic.MatchString("2019 · Movie") {
		t.Error("episodic")
	}
}
