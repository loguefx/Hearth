package display

import (
	"encoding/json"
	"testing"
)

const sample = `{"name":"HDMI-A-1","make":"LG Electronics","model":"LG TV SSCR2","active":true,
 "current_mode":{"width":1920,"height":1080,"refresh":60000},
 "modes":[{"width":3840,"height":2160,"refresh":60000},{"width":3840,"height":2160,"refresh":30000},
  {"width":3840,"height":2160,"refresh":60000},{"width":1920,"height":1080,"refresh":60000},
  {"width":1920,"height":1080,"refresh":59940},{"width":1280,"height":720,"refresh":60000},
  {"width":720,"height":480,"refresh":60000},{"width":2560,"height":1440,"refresh":120000}]}`

func TestModes(t *testing.T) {
	var o swayOutput
	if err := json.Unmarshal([]byte(sample), &o); err != nil {
		t.Fatal(err)
	}
	ms := Modes(o)
	var got []string
	for _, m := range ms {
		got = append(got, m.Label)
	}
	want := []string{"4K · 60 Hz", "4K · 30 Hz", "1440p · 120 Hz", "1080p · 60 Hz", "1080p · 59.94 Hz", "720p · 60 Hz"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v", got)
		}
	}
	if !ms[3].Current || ms[3].ID != "1920x1080@60" {
		t.Errorf("current: %+v", ms[3])
	}
	defer func(f func(string) (int, int)) { preferredSize = f }(preferredSize)
	preferredSize = func(string) (int, int) { return 0, 0 }
	best, _ := Best(o)
	if best.Width != 3840 || best.Refresh != 60000 {
		t.Errorf("best %+v", best)
	}

	// The kernel's preferred size wins over "biggest".
	for _, c := range []struct{ w, h, wantW, wantHz int }{
		{1920, 1080, 1920, 60000},  // 60 beats 59.94
		{2560, 1440, 2560, 120000}, // only offered above 60 Hz
		{0, 0, 3840, 60000},        // unknown: biggest up to 60 Hz
		{1024, 768, 3840, 60000},   // not in sway's list: same
	} {
		preferredSize = func(string) (int, int) { return c.w, c.h }
		if b, _ := Best(o); b.Width != c.wantW || b.Refresh != c.wantHz {
			t.Errorf("preferred %dx%d: got %+v", c.w, c.h, b)
		}
	}
}

func TestRateFor(t *testing.T) {
	mk := func(hz ...int) swayOutput {
		o := swayOutput{CurrentMode: swayMode{3840, 2160, 60000, false}}
		for _, r := range hz {
			o.Modes = append(o.Modes, swayMode{3840, 2160, r, false})
		}
		o.Modes = append(o.Modes, swayMode{1920, 1080, 23976, false}) // other size: never picked
		return o
	}
	all := mk(60000, 59940, 50000, 30000, 25000, 24000, 23976)
	for _, c := range []struct {
		fps  float64
		o    swayOutput
		want int // mHz, 0 = stay
	}{
		{23.976, all, 23976},
		{24, all, 24000},
		{25, all, 25000},
		{50, all, 50000},
		{30, all, 0},                          // 60 Hz already fits
		{29.97, all, 59940},                   // 59.94 exact beats 60 near
		{23.976, mk(60000, 24000), 24000},     // no 23.976: the near one
		{23.976, mk(60000, 50000), 0},         // nothing fits: stay
		{24, mk(60000, 48000, 120000), 48000}, // lowest multiple
		{0, all, 0},
	} {
		m, ok := RateFor(c.o, c.fps)
		got := 0
		if ok {
			got = m.Refresh
		}
		if got != c.want {
			t.Errorf("fps %v: got %d, want %d", c.fps, got, c.want)
		}
	}
}
