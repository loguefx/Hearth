package party

import (
	"bytes"
	"io"
	"math"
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
		{"in step", play, 100.002, false, func(s Step) bool { return s.Speed == 1 && !s.Seek && !s.Pause }},
		{"a bit behind: faster", play, 99.97, false, func(s Step) bool { return s.Speed > 1 && s.Speed <= 1+MaxNudge }},
		{"a bit ahead: slower", play, 100.03, false, func(s Step) bool { return s.Speed < 1 && s.Speed >= 1-MaxNudge }},
		{"far behind: jump ahead", play, 90, false, func(s Step) bool { return s.Seek && s.SeekTo == 100+SeekLead && s.Pause }},
		{"ahead: wait", play, 100.8, false, func(s Step) bool {
			return s.Pause && s.Unpause && s.Wait > 790*time.Millisecond && s.Wait < 810*time.Millisecond
		}},
		{"paused ahead (after a jump): wait", play, 101.5, true, func(s Step) bool { return !s.Pause && s.Unpause && s.Wait > time.Second }},
		{"paused slightly behind: go", play, 99.97, true, func(s Step) bool { return s.Unpause && s.Wait == 0 }},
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

// The sound check is a proper WAV whose clicks fall exactly on each second.
func TestSoundCheck(t *testing.T) {
	sc := NewSoundCheck()
	b, err := io.ReadAll(io.LimitReader(sc, 44+48000*2*2))
	if err != nil || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		t.Fatal(err)
	}
	at := func(sample int) int16 { o := 44 + sample*2; return int16(uint16(b[o]) | uint16(b[o+1])<<8) }
	loud := func(from, to int) bool {
		for i := from; i < to; i++ {
			if at(i) > 1000 || at(i) < -1000 {
				return true
			}
		}
		return false
	}
	if !loud(0, 192) || loud(200, 48000) || !loud(48000, 48192) {
		t.Fatal("clicks aren't on the second")
	}
	// Seeking reads the same bytes.
	sc.Seek(44+48000*2, io.SeekStart)
	c := make([]byte, 100)
	io.ReadFull(sc, c)
	if !bytes.Equal(c, b[44+48000*2:44+48000*2+100]) {
		t.Fatal("seek")
	}
}

func TestNudge(t *testing.T) {
	for _, c := range []struct{ diff, want float64 }{
		{0.1, 0.95}, {-0.03, 1.05}, {0.01, 0.99}, {-0.006, 1.01}, {0.003, 0.998}, {-0.002, 1.002},
	} {
		if got := Nudge(c.diff); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("Nudge(%v) = %v, want %v", c.diff, got, c.want)
		}
	}
}

func TestSmoother(t *testing.T) {
	var m Smoother
	st := State{Playing: true, Pos: 1, At: 1}
	if _, ok := m.Add(st, 0.002); ok {
		t.Fatal("decided on one reading")
	}
	m.Add(st, 0.001)
	if d, ok := m.Add(st, -0.074); !ok || d != 0.001 { // a bad reading doesn't count
		t.Fatal(d, ok)
	}
	if d, ok := m.Add(st, 3); !ok || d != 3 { // far off: at once
		t.Fatal(d)
	}
	if _, ok := m.Add(State{Pos: 5}, 0.002); ok { // new timeline: start again
		t.Fatal("kept old readings")
	}
}

func TestSuccessor(t *testing.T) {
	v := View{Members: []Member{{ID: "host", Host: true, CanHost: true}, {ID: "kitchen"}, {ID: "bedroom", CanHost: true}, {ID: "den", CanHost: true}}}
	if got := v.Successor("host"); got != "bedroom" {
		t.Fatal(got)
	}
	if got := (View{Members: []Member{{ID: "host"}, {ID: "kitchen"}}}).Successor("host"); got != "" {
		t.Fatal(got)
	}
}

func TestWallView(t *testing.T) {
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	if z, x, y := WallView(2, 1, 0, 0); !near(z, 1) || !near(x, 0.25) || !near(y, 0) {
		t.Fatal("2×1 left", z, x, y)
	}
	if _, x, _ := WallView(2, 1, 1, 0); !near(x, -0.25) {
		t.Fatal("2×1 right", x)
	}
	if z, x, y := WallView(2, 2, 1, 0); !near(z, 1) || !near(x, -0.25) || !near(y, 0.25) {
		t.Fatal("2×2 top right", z, x, y)
	}
	if _, x, _ := WallView(3, 1, 1, 0); !near(x, 0) {
		t.Fatal("3×1 middle", x)
	}
	if z, _, _ := WallView(0, 0, 0, 0); z != 0 {
		t.Fatal("off")
	}
}
