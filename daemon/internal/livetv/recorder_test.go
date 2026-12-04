package livetv

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRecorder(t *testing.T) {
	padAfter = 0
	tuner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for { // a live stream: keeps sending until the recorder hangs up
			if _, err := w.Write(make([]byte, 188*100)); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			time.Sleep(20 * time.Millisecond)
		}
	}))
	defer tuner.Close()
	dir := t.TempDir()
	r := &Recorder{Log: slog.Default(), File: filepath.Join(dir, "rec.json"), Dir: func() string { return dir },
		URL: func(ctx context.Context, ch string) (string, error) { return tuner.URL + "/auto/v4.1", nil }}
	now := time.Now()
	if err := r.Add(Recording{ID: "p1", ProgramID: "p1", ChannelID: "hd:X:4.1", Title: "News: Tonight", Start: now, End: now.Add(1500 * time.Millisecond), State: "scheduled"}); err != nil {
		t.Fatal(err)
	}
	if r.Add(Recording{ID: "old", End: now.Add(-time.Minute)}) == nil {
		t.Fatal("past programme accepted")
	}
	if !r.Set()["p1"] {
		t.Fatal("not marked")
	}
	r.Tick(context.Background())
	if l := r.List(); l[0].State != "recording" {
		t.Fatal(l[0].State)
	}
	time.Sleep(2500 * time.Millisecond)
	l := r.List()
	if l[0].State != "done" {
		t.Fatalf("%+v", l[0])
	}
	st, err := os.Stat(l[0].Path)
	if err != nil || st.Size() < 188*100*10 || filepath.Base(l[0].Path) != "News  Tonight ("+now.Format("2006-01-02 1504")+").ts" && filepath.Base(l[0].Path) != "News Tonight ("+now.Format("2006-01-02 1504")+").ts" {
		t.Fatalf("%v %v", l[0].Path, err)
	}
	// Kept across restarts.
	r2 := &Recorder{File: r.File}
	if len(r2.List()) != 1 || r2.List()[0].State != "done" {
		t.Fatal("not saved")
	}
}
