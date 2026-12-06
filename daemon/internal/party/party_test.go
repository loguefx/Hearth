package party

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestExpected(t *testing.T) {
	t0 := time.Unix(1000, 0)
	st := State{Playing: true, Pos: 10, At: t0.UnixNano()}
	if got := st.Expected(t0.Add(2500 * time.Millisecond)); got != 12.5 {
		t.Fatal(got)
	}
	if got := st.Expected(t0.Add(-time.Second)); got != 10 { // start in the future: hold
		t.Fatal(got)
	}
	st.Playing = false
	if got := st.Expected(t0.Add(time.Hour)); got != 10 {
		t.Fatal(got)
	}
}

func TestOffset(t *testing.T) {
	base := time.Unix(5000, 0)
	hostAhead := 250 * time.Millisecond
	mk := func(start time.Duration, up, down time.Duration) Sample {
		sent := base.Add(start)
		return Sample{Sent: sent, Host: sent.Add(up).Add(hostAhead).UnixNano(), Received: sent.Add(up + down)}
	}
	s := []Sample{
		mk(0, time.Millisecond, time.Millisecond),
		mk(time.Second, 40*time.Millisecond, time.Millisecond), // slow one way: ignored
		mk(2*time.Second, time.Millisecond, time.Millisecond),
		mk(3*time.Second, time.Millisecond, 30*time.Millisecond),
		mk(4*time.Second, 2*time.Millisecond, 2*time.Millisecond),
		mk(5*time.Second, time.Millisecond, time.Millisecond),
	}
	off, rtt, ok := Offset(s)
	if !ok || off < hostAhead-time.Millisecond || off > hostAhead+time.Millisecond || rtt != 2*time.Millisecond {
		t.Fatal(off, rtt)
	}
}

func TestPlan(t *testing.T) {
	now := time.Unix(2000, 0)
	play := State{Playing: true, Pos: 100, At: now.UnixNano()}
	cases := []struct {
		name   string
		st     State
		pos    float64
		paused bool
		check  func(Step) bool
	}{
		{"in step", play, 100.003, false, func(s Step) bool { return s.Speed == 1 && !s.Seek && !s.Pause }},
		{"a bit behind: faster", play, 99.9, false, func(s Step) bool { return s.Speed > 1 && s.Speed <= 1+MaxNudge }},
		{"a bit ahead: slower", play, 100.1, false, func(s Step) bool { return s.Speed < 1 && s.Speed >= 1-MaxNudge }},
		{"far behind: jump ahead", play, 90, false, func(s Step) bool { return s.Seek && s.SeekTo == 100+SeekLead && s.Pause }},
		{"ahead: wait", play, 100.8, false, func(s Step) bool {
			return s.Pause && s.Unpause && s.Wait > 790*time.Millisecond && s.Wait < 810*time.Millisecond
		}},
		{"paused ahead (after a jump): wait", play, 101.5, true, func(s Step) bool { return !s.Pause && s.Unpause && s.Wait > time.Second }},
		{"paused slightly behind: go", play, 99.95, true, func(s Step) bool { return s.Unpause && s.Wait == 0 }},
		{"start time ahead: wait for it", State{Playing: true, Pos: 100, At: now.Add(400 * time.Millisecond).UnixNano()}, 100, true, func(s Step) bool {
			return s.Unpause && s.Wait > 390*time.Millisecond && s.Wait < 410*time.Millisecond
		}},
		{"group paused", State{Pos: 50}, 50.01, false, func(s Step) bool { return s.Pause && !s.Seek }},
		{"group paused elsewhere", State{Pos: 50}, 60, true, func(s Step) bool { return !s.Pause && s.Seek && s.SeekTo == 50 }},
	}
	for _, c := range cases {
		if s := Plan(c.st, now, c.pos, c.paused); !c.check(s) {
			t.Errorf("%s: %+v", c.name, s)
		}
	}
}

// Many viewers, one upstream connection, and a late viewer gets the backlog.
func TestRelay(t *testing.T) {
	upstreamHits := 0
	feed := make(chan []byte)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits++
		fl := w.(http.Flusher)
		w.Header().Set("Content-Type", "video/mp2t")
		fl.Flush()
		for b := range feed {
			w.Write(b)
			fl.Flush()
		}
	}))
	defer up.Close()
	idle := make(chan struct{})
	r := NewRelay(up.URL, func() { close(idle) })
	if err := r.Start(); err != nil {
		t.Fatal(err)
	}
	chunk := bytes.Repeat([]byte{0x47}, 188*350)
	feed <- chunk
	feed <- chunk
	time.Sleep(100 * time.Millisecond)
	srv := httptest.NewServer(r)
	defer srv.Close()
	read := func() int {
		resp, err := http.Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b := make([]byte, 2*len(chunk))
		n, _ := io.ReadFull(resp.Body, b)
		return n
	}
	if n := read(); n != 2*len(chunk) { // two backlog chunks
		t.Fatal("viewer 1 got", n)
	}
	if n := read(); n != 2*len(chunk) {
		t.Fatal("viewer 2 got", n)
	}
	close(feed)
	select {
	case <-idle:
	case <-time.After(3 * time.Second):
		t.Fatal("relay didn't stop with its upstream")
	}
	if upstreamHits != 1 {
		t.Fatal("upstream opened", upstreamHits, "times")
	}
}
