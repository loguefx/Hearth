package profiles

import (
	"os"
	"path/filepath"
	"testing"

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
