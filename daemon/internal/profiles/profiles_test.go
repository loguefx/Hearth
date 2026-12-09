package profiles

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hearth/internal/config"
)

func TestProfiles(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	if c := s.Current(); c.ID != Default || len(s.List()) != 1 {
		t.Fatalf("fresh: %+v", c)
	}
	if s.WatchFile(Default) != filepath.Join(dir, "watch.json") || s.AppData(Default) != filepath.Join(dir, "profiles") {
		t.Fatal("default profile must keep the old paths")
	}
	kid, err := s.Add("  Alex  ", "")
	if err != nil || kid.Name != "Alex" || kid.Color == "" {
		t.Fatal(kid, err)
	}
	if _, err := s.Add("   ", ""); err == nil {
		t.Fatal("empty name accepted")
	}
	s.SetJellyfin(kid.ID, config.Jellyfin{UserName: "alex", Token: "secret"})
	for _, p := range s.List() {
		if p.ID == kid.ID && p.JellyfinUser != "alex" {
			t.Fatal("linked user not listed")
		}
	}
	s.SetCurrent(kid.ID)
	if err := s.Remove(kid.ID); err == nil {
		t.Fatal("removed the profile in use")
	}
	// Reopens with the same state.
	s2 := Open(dir)
	if s2.Current().ID != kid.ID || s2.Current().Jellyfin.Token != "secret" {
		t.Fatalf("reload: %+v", s2.Current())
	}
	s2.SetCurrent(Default)
	_ = os.MkdirAll(s2.UserDir(kid.ID), 0o700)
	if err := s2.Remove(kid.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s2.UserDir(kid.ID)); !os.IsNotExist(err) {
		t.Fatal("profile data left behind")
	}
	if err := s2.Remove(Default); err == nil {
		t.Fatal("removed the last profile")
	}
}

func TestProfilesMerge(t *testing.T) {
	a, b := Open(t.TempDir()), Open(t.TempDir())
	sam, _ := a.Add("Sam", "")
	if !b.Merge(a.Snapshot()) || len(b.List()) != 2 {
		t.Fatalf("new person not shared: %+v", b.List())
	}
	_ = b.Update(sam.ID, "Samantha", "")
	a.Merge(b.Snapshot())
	if p, _ := a.Get(sam.ID); p.Name != "Samantha" {
		t.Fatalf("rename not shared: %+v", p)
	}
	_ = a.Remove(sam.ID)
	b.Merge(a.Snapshot())
	if _, ok := b.Get(sam.ID); ok {
		t.Fatal("removal not shared")
	}
	b.Merge(a.Snapshot())
	a.Merge(b.Snapshot())
	if _, ok := a.Get(sam.ID); ok {
		t.Fatal("removed person came back")
	}
}

func TestPINAndLimits(t *testing.T) {
	s := Open(t.TempDir())
	if s.HasPIN() || s.CheckPIN("1234") {
		t.Fatal("no PIN yet")
	}
	if s.SetPIN("12a4") == nil || s.SetPIN("123") == nil {
		t.Fatal("bad PINs accepted")
	}
	if err := s.SetPIN("2468"); err != nil || !s.CheckPIN("2468") || s.CheckPIN("2469") {
		t.Fatal("PIN check")
	}
	if strings.Contains(s.f.PIN, "2468") {
		t.Fatal("PIN stored in the clear")
	}

	kid, _ := s.Add("Mia", "")
	if err := s.SetRules(kid.ID, Rules{Kids: true, Locked: true, DailyMinutes: 2, MaxAge: 9}); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Get(kid.ID); p.Locked || !p.Kids {
		t.Fatal("kids profiles aren't locked")
	}
	day := "2026-12-04"
	Today = func() string { return day }
	if s.Left(kid.ID) != 2 || s.AddMinute(kid.ID) != 1 || s.AddMinute(kid.ID) != 0 {
		t.Fatal("counting")
	}
	s.Extend(kid.ID, 30)
	if s.Left(kid.ID) != 30 {
		t.Fatal("extend", s.Left(kid.ID))
	}
	day = "2026-12-05" // a new day starts afresh
	if s.Left(kid.ID) != 2 || s.AddMinute(kid.ID) != 1 {
		t.Fatal("new day", s.Left(kid.ID))
	}
	if s.Left(Default) != -1 || s.AddMinute(Default) != -1 {
		t.Fatal("adult profiles have no limit")
	}
	// Saved and read back.
	s2 := Open(s.dir)
	if !s2.CheckPIN("2468") || s2.Left(kid.ID) != 1 {
		t.Fatal("not saved")
	}
	for _, l := range s2.List() {
		if l.ID == kid.ID && (l.UsedToday != 1 || l.Allowed != 2 || l.MaxAge != 9) {
			t.Fatalf("public %+v", l)
		}
	}
}

func TestRatings(t *testing.T) {
	for r, want := range map[string]int{"PG-13": 13, "TV-Y7": 7, "us-PG": 10, "TV-MA": 17, "G": 0} {
		if a, ok := RatingAge(r); !ok || a != want {
			t.Errorf("%s = %d", r, a)
		}
	}
	if _, ok := RatingAge(""); ok {
		t.Error("unrated")
	}
	if JellyfinRating(0) != "" || JellyfinRating(9) != "TV-Y7" || JellyfinRating(13) != "PG-13" {
		t.Error("jellyfin ratings")
	}
}

func TestBedtime(t *testing.T) {
	at := func(hm string) time.Time {
		tt, _ := time.Parse("15:04", hm)
		return time.Date(2026, 12, 9, tt.Hour(), tt.Minute(), 0, 0, time.Local)
	}
	r := Rules{Kids: true, Bedtime: "20:00", WakeUp: "07:00"}
	for hm, want := range map[string]bool{"19:59": false, "20:00": true, "23:30": true, "03:00": true, "06:59": true, "07:00": false, "12:00": false} {
		if InBedtime(r, at(hm)) != want {
			t.Errorf("%s: want %v", hm, want)
		}
	}
	nap := Rules{Kids: true, Bedtime: "13:00", WakeUp: "15:00"}
	if !InBedtime(nap, at("14:00")) || InBedtime(nap, at("16:00")) {
		t.Error("daytime window")
	}
	if InBedtime(Rules{Bedtime: "20:00", WakeUp: "07:00"}, at("21:00")) {
		t.Error("not a kids profile")
	}
	if m := MinutesToBedtime(r, at("19:50")); m != 10 {
		t.Errorf("minutes to bedtime = %d", m)
	}

	s := Open(t.TempDir())
	kid, _ := s.Add("Mia", "")
	if err := s.SetRules(kid.ID, Rules{Kids: true, Bedtime: "8pm"}); err == nil {
		t.Error("bad bedtime accepted")
	}
	_ = s.SetRules(kid.ID, Rules{Kids: true, Bedtime: "20:00"})
	if p, _ := s.Get(kid.ID); p.WakeUp != "07:00" {
		t.Errorf("default wake-up = %q", p.WakeUp)
	}
	Now = func() time.Time { return at("21:00") }
	defer func() { Now = time.Now }()
	if !s.Asleep(kid.ID) {
		t.Error("should be asleep at 21:00")
	}
	s.StayUp(kid.ID, 30*time.Minute)
	if s.Asleep(kid.ID) {
		t.Error("staying up")
	}
	Now = func() time.Time { return at("21:31") }
	if !s.Asleep(kid.ID) {
		t.Error("stay-up should have ended")
	}
}
