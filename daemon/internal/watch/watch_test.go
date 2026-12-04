package watch

import (
	"path/filepath"
	"testing"
	"time"
)

func TestMerge(t *testing.T) {
	dir := t.TempDir()
	a, _ := Open(filepath.Join(dir, "a.json"))
	b, _ := Open(filepath.Join(dir, "b.json"))
	a.Upsert(Entry{AppID: "netflix", Title: "Dark", Position: 100, Duration: 3000})
	a.Upsert(Entry{AppID: "hulu", Title: "The Bear", Position: 50, Duration: 1800})
	// The other TV gets both.
	if !b.Merge(a.Snapshot()) || len(b.List()) != 2 {
		t.Fatalf("first merge: %v", b.List())
	}
	if b.Merge(a.Snapshot()) {
		t.Fatal("nothing new should mean no change")
	}
	// Watched further on b; finished on a: the removal is newer, so it wins on both.
	time.Sleep(5 * time.Millisecond)
	b.Upsert(Entry{AppID: "netflix", Title: "Dark", Position: 900, Duration: 3000})
	time.Sleep(5 * time.Millisecond)
	a.Upsert(Entry{AppID: "netflix", Title: "Dark", Position: 2990, Duration: 3000}) // finished
	b.Merge(a.Snapshot())
	a.Merge(b.Snapshot())
	for _, s := range []*Store{a, b} {
		if _, ok := s.Get(Key("netflix", "Dark")); ok {
			t.Fatal("finished show came back")
		}
	}
	// Newer progress elsewhere wins.
	time.Sleep(5 * time.Millisecond)
	b.Upsert(Entry{AppID: "hulu", Title: "The Bear", Position: 1200, Duration: 1800})
	a.Merge(b.Snapshot())
	if e, _ := a.Get(Key("hulu", "The Bear")); e.Position != 1200 {
		t.Fatalf("newer position lost: %v", e.Position)
	}
	// Removal records survive a restart.
	a2, _ := Open(filepath.Join(dir, "a.json"))
	if _, r := a2.Snapshot(); r[Key("netflix", "Dark")].IsZero() {
		t.Fatal("removal not saved")
	}
}
