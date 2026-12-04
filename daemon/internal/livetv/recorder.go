package livetv

// Recordings from HDHomeRun tuners, made on this TV: the channel's stream saved as a .ts file
// (plays in Local Files) from a minute before the start to two minutes after the end.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	padBefore = time.Minute
	padAfter  = 2 * time.Minute
)

type Recorder struct {
	Log  *slog.Logger
	File string        // where the list is kept
	Dir  func() string // where recordings go
	// URL gives the stream to record for a channel.
	URL  func(ctx context.Context, channelID string) (string, error)
	HTTP *http.Client
	// Now is the clock (a variable for tests).
	Now func() time.Time

	mu      sync.Mutex
	list    []Recording
	running map[string]context.CancelFunc
	loaded  bool
}

func (r *Recorder) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Recorder) load() {
	if r.loaded {
		return
	}
	r.loaded = true
	if b, err := os.ReadFile(r.File); err == nil {
		_ = json.Unmarshal(b, &r.list)
	}
	for i := range r.list { // a restart in the middle of one: it's over
		if r.list[i].State == "recording" {
			r.list[i].State, r.list[i].Error = "failed", "Hearth restarted while recording"
		}
	}
	if r.running == nil {
		r.running = map[string]context.CancelFunc{}
	}
}

func (r *Recorder) save() {
	b, _ := json.MarshalIndent(r.list, "", "  ")
	_ = os.MkdirAll(filepath.Dir(r.File), 0o755)
	tmp := r.File + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, r.File)
	}
}

func (r *Recorder) Add(rec Recording) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	if !rec.End.After(r.now()) {
		return errors.New("that programme has already finished")
	}
	for _, x := range r.list {
		if x.ID == rec.ID && x.State != "failed" {
			return nil
		}
	}
	r.list = append(r.list, rec)
	r.save()
	return nil
}

func (r *Recorder) Cancel(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	for i, x := range r.list {
		if x.ID == id {
			if stop := r.running[id]; stop != nil {
				stop()
			}
			if x.State == "scheduled" {
				r.list = append(r.list[:i], r.list[i+1:]...)
			}
			r.save()
			return nil
		}
	}
	return errors.New("no such recording")
}

func (r *Recorder) List() []Recording {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.load()
	return append([]Recording(nil), r.list...)
}

// Set: the programme ids with a recording set or going.
func (r *Recorder) Set() map[string]bool {
	out := map[string]bool{}
	for _, x := range r.List() {
		if x.State == "scheduled" || x.State == "recording" {
			out[x.ProgramID] = true
		}
	}
	return out
}

func sortRecordings(l []Recording) {
	sort.SliceStable(l, func(i, j int) bool { return l[i].Start.Before(l[j].Start) })
}

// Run starts recordings when they're due, until ctx ends.
func (r *Recorder) Run(ctx context.Context) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		r.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Tick starts the recordings that are due and forgets old finished ones (files stay).
func (r *Recorder) Tick(ctx context.Context) {
	r.mu.Lock()
	r.load()
	now := r.now()
	var due []Recording
	kept := r.list[:0]
	for _, x := range r.list {
		if (x.State == "done" || x.State == "failed") && now.Sub(x.End) > 14*24*time.Hour {
			continue
		}
		if x.State == "scheduled" && !now.Before(x.Start.Add(-padBefore)) {
			if now.After(x.End) {
				x.State, x.Error = "failed", "missed (the TV was off)"
			} else {
				x.State = "recording"
				due = append(due, x)
			}
		}
		kept = append(kept, x)
	}
	r.list = kept
	r.save()
	r.mu.Unlock()
	for _, x := range due {
		go r.record(ctx, x)
	}
}

func (r *Recorder) set(id string, f func(*Recording)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.list {
		if r.list[i].ID == id {
			f(&r.list[i])
		}
	}
	r.save()
}

func safeName(s string) string {
	s = strings.Map(func(c rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, c) || c < 32 {
			return ' '
		}
		return c
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

func (r *Recorder) record(parent context.Context, x Recording) {
	ctx, cancel := context.WithDeadline(parent, x.End.Add(padAfter))
	r.mu.Lock()
	r.running[x.ID] = cancel
	r.mu.Unlock()
	defer func() {
		cancel()
		r.mu.Lock()
		delete(r.running, x.ID)
		r.mu.Unlock()
	}()
	fail := func(err error) {
		r.Log.Warn("recording failed", "title", x.Title, "err", err)
		r.set(x.ID, func(y *Recording) { y.State, y.Error = "failed", err.Error() })
	}
	u, err := r.URL(ctx, x.ChannelID)
	if err != nil {
		fail(err)
		return
	}
	name := x.Title
	if x.Episode != "" {
		name += " - " + x.Episode
	}
	dir := filepath.Join(r.Dir(), "Recordings")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fail(err)
		return
	}
	path := filepath.Join(dir, fmt.Sprintf("%s (%s).ts", safeName(name), x.Start.Local().Format("2006-01-02 1504")))
	f, err := os.Create(path)
	if err != nil {
		fail(err)
		return
	}
	defer f.Close()
	r.set(x.ID, func(y *Recording) { y.Path = path })
	r.Log.Info("recording", "title", x.Title, "to", path)
	client := r.HTTP
	if client == nil {
		client = &http.Client{}
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	resp, err := client.Do(req)
	if err != nil {
		fail(err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		fail(fmt.Errorf("the tuner said %s (all its tuners may be in use)", resp.Status))
		return
	}
	n, err := io.Copy(f, resp.Body)
	// Ending at the deadline is how a recording normally finishes.
	if err != nil && !errors.Is(ctx.Err(), context.DeadlineExceeded) && !errors.Is(err, context.DeadlineExceeded) {
		if errors.Is(ctx.Err(), context.Canceled) && n > 0 {
			r.set(x.ID, func(y *Recording) { y.State, y.Error = "done", "stopped early" })
			return
		}
		fail(err)
		return
	}
	if n == 0 {
		fail(errors.New("no picture came from the tuner"))
		return
	}
	r.set(x.ID, func(y *Recording) { y.State = "done" })
	r.Log.Info("recording done", "title", x.Title, "bytes", n)
}
