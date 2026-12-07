package cast

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// One session per device: several sockets open and close, and a quick reconnect doesn't
// end it.
func TestMirrorWatch(t *testing.T) {
	var starts, stops atomic.Int32
	m := &Mirror{OnStart: func() { starts.Add(1) }, OnStop: func() { stops.Add(1) }}
	log := strings.Join([]string{
		"Accepted IPv4 client on socket 31",
		"Client identified as User-Agent: AirPlay/770.8.1",
		"Accepted IPv4 client on socket 33",
		"Connection closed for socket 33",
		"Connection closed for socket 31",
		"Accepted IPv4 client on socket 35", // back within 3 s: the same session
		"Connection closed for socket 35",
	}, "\n")
	m.watch(strings.NewReader(log))
	time.Sleep(3500 * time.Millisecond)
	if starts.Load() != 1 || stops.Load() != 1 {
		t.Fatalf("starts %d stops %d", starts.Load(), stops.Load())
	}
}

func TestMirrorArgs(t *testing.T) {
	a := strings.Join(MirrorArgs("Living room", true), " ")
	for _, want := range []string{"-n Living room", "-nh", "-fs", "-hls", "-as pulsesink", "-v4l2"} {
		if !strings.Contains(a, want) {
			t.Errorf("%q missing %q", a, want)
		}
	}
}
