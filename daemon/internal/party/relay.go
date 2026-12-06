package party

import (
	"context"
	"io"
	"net/http"
	"sync"
	"time"
)

// Relay reads one live stream (a TV channel from the tuner) once and hands it to every TV
// in the party, so the whole house uses one tuner. Each new viewer first gets the last few
// seconds, so everyone can line up on the same moment.
type Relay struct {
	URL     string
	Backlog int // bytes kept for new viewers
	// OnIdle runs when the stream stops for good (frees the tuner).
	OnIdle func()

	mu      sync.Mutex
	subs    map[chan []byte]struct{}
	recent  [][]byte
	held    int
	cancel  context.CancelFunc
	stopped bool
	err     error
}

func NewRelay(url string, onIdle func()) *Relay {
	return &Relay{URL: url, Backlog: 6 << 20, OnIdle: onIdle, subs: map[chan []byte]struct{}{}}
}

// NewRelayFrom relays what a program writes (the whole-house music's encoder) instead of
// a URL. Start it with StartFrom.
func NewRelayFrom(onIdle func()) *Relay {
	return &Relay{Backlog: 256 << 10, OnIdle: onIdle, subs: map[chan []byte]struct{}{}}
}

// StartFrom relays body (closed when the relay stops); stop cancels its producer.
func (r *Relay) StartFrom(body io.ReadCloser, stop func()) {
	r.mu.Lock()
	r.cancel = stop
	r.mu.Unlock()
	go r.pump(body)
}

// Start opens the upstream stream.
func (r *Relay) Start() error {
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, "GET", r.URL, nil)
	if err != nil {
		cancel()
		return err
	}
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		cancel()
		return err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel()
		return &statusErr{resp.Status}
	}
	r.mu.Lock()
	r.cancel = cancel
	r.mu.Unlock()
	go r.pump(resp.Body)
	return nil
}

type statusErr struct{ s string }

func (e *statusErr) Error() string { return "the tuner answered " + e.s }

func (r *Relay) pump(body io.ReadCloser) {
	defer body.Close()
	for {
		buf := make([]byte, 188*350) // up to ~64 KB: whatever has arrived (a slow stream isn't held back)
		n, err := body.Read(buf)
		if n > 0 {
			r.publish(buf[:n])
		}
		if err != nil {
			r.Stop()
			return
		}
	}
}

func (r *Relay) publish(b []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.recent = append(r.recent, b)
	r.held += len(b)
	for r.held > r.Backlog && len(r.recent) > 1 {
		r.held -= len(r.recent[0])
		r.recent = r.recent[1:]
	}
	for c := range r.subs {
		select {
		case c <- b:
		default: // a viewer that can't keep up is dropped (its player reconnects)
			delete(r.subs, c)
			close(c)
		}
	}
}

// Stop closes the upstream stream and every viewer.
func (r *Relay) Stop() {
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return
	}
	r.stopped = true
	if r.cancel != nil {
		r.cancel()
	}
	for c := range r.subs {
		close(c)
	}
	r.subs = map[chan []byte]struct{}{}
	idle := r.OnIdle
	r.mu.Unlock()
	if idle != nil {
		idle()
	}
}

// ServeHTTP streams to one viewer: the backlog, then live.
func (r *Relay) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		http.Error(w, "the channel stopped", http.StatusGone)
		return
	}
	c := make(chan []byte, 512)
	back := append([][]byte(nil), r.recent...)
	r.subs[c] = struct{}{}
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		if _, ok := r.subs[c]; ok {
			delete(r.subs, c)
			close(c)
		}
		r.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Cache-Control", "no-store")
	fl, _ := w.(http.Flusher)
	for _, b := range back {
		if _, err := w.Write(b); err != nil {
			return
		}
	}
	if fl != nil {
		fl.Flush() // the player can start on the backlog straight away
	}
	for {
		select {
		case <-req.Context().Done():
			return
		case b, ok := <-c:
			if !ok {
				return
			}
			if _, err := w.Write(b); err != nil {
				return
			}
			if fl != nil && len(c) == 0 {
				fl.Flush()
			}
		case <-time.After(30 * time.Second):
			return // nothing from the tuner for 30 s
		}
	}
}
