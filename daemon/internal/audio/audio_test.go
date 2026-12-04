package audio

import (
	"context"
	"os"
	"testing"
)

func TestParseVolume(t *testing.T) {
	for in, want := range map[string][2]any{
		"Volume: 0.40\n":         {40, false},
		"Volume: 1.00 [MUTED]\n": {100, true},
		"":                       {0, false},
	} {
		v, m := ParseVolume(in)
		if v != want[0].(int) || m != want[1].(bool) {
			t.Errorf("%q: got %d %v", in, v, m)
		}
	}
}

func TestFriendly(t *testing.T) {
	for _, c := range [][4]string{
		{"Navi 31 HDMI/DP Audio", "Digital Stereo (HDMI 2) Output", "pci", "TV or receiver (HDMI 2)"},
		{"Starship/Matisse HD Audio Controller", "Digital Stereo (IEC958) Output", "pci", "Optical / digital out"},
		{"Built-in Audio", "Analog Stereo Output", "pci", "Headphones / speakers (analog)"},
		{"WH-1000XM4", "High Fidelity Playback (A2DP Sink, codec SBC)", "bluetooth", "WH-1000XM4"},
	} {
		if got, _ := friendly(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("%v: got %q", c, got)
		}
	}
}

// Reads this PC's real PipeWire setup (read-only); run with HEARTH_AUDIO_LIVE=1.
func TestLive(t *testing.T) {
	if os.Getenv("HEARTH_AUDIO_LIVE") == "" {
		t.Skip("set HEARTH_AUDIO_LIVE=1")
	}
	st, err := Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range st.Outputs {
		t.Logf("%-12s current=%-5v %s · %s", o.ID, o.Current, o.Name, o.Detail)
	}
	t.Logf("volume %d muted %v", st.Volume, st.Muted)
}
