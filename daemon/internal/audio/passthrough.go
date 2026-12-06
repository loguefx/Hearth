package audio

// Surround passthrough: Dolby Digital (Plus, with Atmos), TrueHD and DTS go to the TV or
// receiver untouched, for it to decode. What it can decode is in the HDMI ELD (the list a
// TV or receiver gives the graphics card), which Linux shows in /proc/asound.

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Codecs, in mpv's --audio-spdif names, that the connected TV or receiver decodes.
var codingTypes = map[string]string{
	"AC-3": "ac3", "E-AC-3/DD+": "eac3", "DD+": "eac3", "E-AC-3": "eac3",
	"DTS": "dts", "DTS-HD": "dts-hd", "MLP": "truehd", "MAT": "truehd",
}

var (
	presentRe = regexp.MustCompile(`(?m)^monitor_present\s+1\s*$`)
	validRe   = regexp.MustCompile(`(?m)^eld_valid\s+1\s*$`)
)

var sadRe = regexp.MustCompile(`(?m)^sad\d+_coding_type\s+\[0x[0-9a-f]+\]\s+(.+?)\s*$`)

// ParseELD reads one ELD file: the screen's name and the passthrough codecs it lists.
func ParseELD(text string) (name string, codecs []string) {
	if !presentRe.MatchString(text) || !validRe.MatchString(text) {
		return "", nil
	}
	if m := regexp.MustCompile(`(?m)^monitor_name\s+(.+?)\s*$`).FindStringSubmatch(text); m != nil {
		name = m[1]
	}
	seen := map[string]bool{}
	for _, m := range sadRe.FindAllStringSubmatch(text, -1) {
		if c := codingTypes[m[1]]; c != "" && !seen[c] {
			seen[c] = true
			codecs = append(codecs, c)
		}
	}
	return name, codecs
}

// eldGlob is where the ELD files are (a variable for tests).
var eldGlob = "/proc/asound/card*/eld#*"

// Receiver describes what's connected over HDMI: its name and the formats it decodes.
func Receiver() (name string, codecs []string) {
	files, _ := filepath.Glob(eldGlob)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if n, c := ParseELD(string(b)); n != "" || len(c) > 0 {
			if len(c) > len(codecs) {
				name, codecs = n, c
			} else if name == "" {
				name = n
			}
		}
	}
	return name, codecs
}

var syncDelayRe = regexp.MustCompile(`(?m)^audio_sync_delay\s+(\d+)\s*$`)

// OutputDelay is how long the TV (or the receiver on its HDMI) takes to play sound it's
// given, as it reports it over HDMI (its "audio latency"), or 0 when it doesn't say.
func OutputDelay() time.Duration {
	files, _ := filepath.Glob(eldGlob)
	best := time.Duration(0)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		best = max(best, ParseSyncDelay(string(b)))
	}
	return best
}

// ParseSyncDelay reads the reported audio delay from one ELD file (connected screens only).
func ParseSyncDelay(text string) time.Duration {
	if !presentRe.MatchString(text) || !validRe.MatchString(text) {
		return 0
	}
	m := syncDelayRe.FindStringSubmatch(text)
	if m == nil {
		return 0
	}
	ms, _ := strconv.Atoi(m[1])
	if ms <= 0 || ms > 500 { // 500 ms is HDMI's maximum; anything else is a bad report
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

var pulseFormat = map[string]string{
	"ac3": "ac3-iec61937", "eac3": "eac3-iec61937", "dts": "dts-iec61937",
	"dts-hd": "dtshd-iec61937", "truehd": "truehd-iec61937",
}

// PreparePassthrough lets the HDMI sound output carry codecs (alongside normal sound) and
// returns the mpv --audio-spdif list, or "" when the output in use isn't HDMI.
func PreparePassthrough(ctx context.Context, codecs []string) string {
	if len(codecs) == 0 {
		return ""
	}
	def, err := run(ctx, "pactl", "get-default-sink")
	if err != nil || !strings.Contains(strings.ToLower(string(def)), "hdmi") {
		return ""
	}
	formats := []string{"pcm"}
	for _, c := range codecs {
		formats = append(formats, pulseFormat[c])
	}
	if _, err := run(ctx, "pactl", "set-sink-formats", sinkIndex(ctx, strings.TrimSpace(string(def))), strings.Join(formats, "; ")); err != nil {
		return ""
	}
	return strings.Join(codecs, ",")
}

func sinkIndex(ctx context.Context, name string) string {
	out, _ := run(ctx, "pactl", "list", "short", "sinks")
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) > 1 && f[1] == name {
			return f[0]
		}
	}
	return name
}
