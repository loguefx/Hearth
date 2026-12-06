package audio

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const avr = `monitor_present		1
eld_valid		1
monitor_name		DENON-AVR
connection_type		HDMI
sad_count		5
sad0_coding_type	[0x1] LPCM
sad0_channels		8
sad1_coding_type	[0x2] AC-3
sad2_coding_type	[0x7] DTS
sad3_coding_type	[0xa] E-AC-3/DD+
sad4_coding_type	[0xb] DTS-HD
sad5_coding_type	[0xc] MLP
`

func TestParseELD(t *testing.T) {
	name, c := ParseELD(avr)
	if name != "DENON-AVR" || !slices.Equal(c, []string{"ac3", "dts", "eac3", "dts-hd", "truehd"}) {
		t.Fatalf("%q %v", name, c)
	}
	// A monitor with only PCM (this PC's), and an unplugged connector.
	if n, c := ParseELD("monitor_present\t\t1\neld_valid\t\t1\nmonitor_name\t\tZOWIE XL LCD\nsad0_coding_type\t[0x1] LPCM\n"); n != "ZOWIE XL LCD" || len(c) != 0 {
		t.Fatalf("%q %v", n, c)
	}
	if n, c := ParseELD("monitor_present\t\t0\neld_valid\t\t0\n"); n != "" || c != nil {
		t.Fatal(n, c)
	}
}

func TestReceiver(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "card0"), 0o755)
	os.WriteFile(filepath.Join(dir, "card0", "eld#0.0"), []byte("monitor_present\t\t0\neld_valid\t\t0\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "card0", "eld#0.1"), []byte(avr), 0o644)
	old := eldGlob
	eldGlob = filepath.Join(dir, "card*", "eld#*")
	defer func() { eldGlob = old }()
	if n, c := Receiver(); n != "DENON-AVR" || len(c) != 5 {
		t.Fatal(n, c)
	}
}

func TestParseSyncDelay(t *testing.T) {
	if d := ParseSyncDelay(avr + "audio_sync_delay\t60\n"); d != 60*time.Millisecond {
		t.Fatal(d)
	}
	if d := ParseSyncDelay(avr + "audio_sync_delay\t0\n"); d != 0 { // doesn't say
		t.Fatal(d)
	}
	if d := ParseSyncDelay("monitor_present\t\t0\neld_valid\t\t0\naudio_sync_delay\t80\n"); d != 0 { // unplugged
		t.Fatal(d)
	}
}
