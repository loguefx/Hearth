// Package display lists and sets the TV's resolution and refresh rate through sway.
//
// The picture is scaled so that it always looks like 1080p (4K at 2×): Hearth's own screens
// and the services' websites stay the same size, just sharper.
package display

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Mode struct {
	ID      string  `json:"id"` // "3840x2160@60"
	Width   int     `json:"width"`
	Height  int     `json:"height"`
	Refresh float64 `json:"refresh"` // Hz
	Label   string  `json:"label"`   // "4K · 60 Hz"
	Current bool    `json:"current"`
}

type Status struct {
	Available bool   `json:"available"`
	Output    string `json:"output,omitempty"` // connector, e.g. HDMI-A-1
	Screen    string `json:"screen,omitempty"` // the TV's own name, e.g. "LG TV SSCR2"
	Modes     []Mode `json:"modes"`
	Current   string `json:"current,omitempty"`
}

type swayMode struct {
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Refresh   int  `json:"refresh"` // mHz
	Preferred bool `json:"preferred"`
}

type swayOutput struct {
	Name        string     `json:"name"`
	Make        string     `json:"make"`
	Model       string     `json:"model"`
	Active      bool       `json:"active"`
	CurrentMode swayMode   `json:"current_mode"`
	Modes       []swayMode `json:"modes"`
}

func swaymsg(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "swaymsg", args...)
	if os.Getenv("SWAYSOCK") == "" {
		dir := os.Getenv("XDG_RUNTIME_DIR")
		if dir == "" {
			dir = fmt.Sprintf("/run/user/%d", os.Getuid())
		}
		if m, _ := filepath.Glob(dir + "/sway-ipc.*.sock"); len(m) > 0 {
			cmd.Env = append(os.Environ(), "SWAYSOCK="+m[0])
		}
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("swaymsg: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return out, nil
}

// Label names a mode the way TV menus do.
func Label(w, h int, hz float64) string {
	name := map[int]string{2160: "4K", 1440: "1440p", 1080: "1080p", 720: "720p", 4320: "8K"}[h]
	if name == "" || (h == 2160 && w != 3840 && w != 4096) || (h == 1080 && w != 1920) || (h == 720 && w != 1280) {
		name = fmt.Sprintf("%d × %d", w, h)
	}
	return fmt.Sprintf("%s · %s Hz", name, trimHz(hz))
}

func trimHz(hz float64) string {
	if math.Abs(hz-math.Round(hz)) < 0.05 {
		return strconv.Itoa(int(math.Round(hz)))
	}
	return strconv.FormatFloat(hz, 'f', 2, 64)
}

func modeID(w, h int, hz float64) string { return fmt.Sprintf("%dx%d@%s", w, h, trimHz(hz)) }

// Modes turns sway's list into a short, sorted menu: biggest first, one entry per
// resolution and refresh rate, nothing below 720p.
func Modes(o swayOutput) []Mode {
	seen := map[string]bool{}
	var out []Mode
	cur := modeID(o.CurrentMode.Width, o.CurrentMode.Height, float64(o.CurrentMode.Refresh)/1000)
	for _, m := range o.Modes {
		hz := float64(m.Refresh) / 1000
		if m.Height < 720 || hz < 23 {
			continue
		}
		id := modeID(m.Width, m.Height, hz)
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, Mode{ID: id, Width: m.Width, Height: m.Height, Refresh: hz, Label: Label(m.Width, m.Height, hz), Current: id == cur})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Width*a.Height != b.Width*b.Height {
			return a.Width*a.Height > b.Width*b.Height
		}
		return a.Refresh > b.Refresh
	})
	return out
}

func outputs(ctx context.Context) ([]swayOutput, error) {
	b, err := swaymsg(ctx, "-t", "get_outputs", "-r")
	if err != nil {
		return nil, err
	}
	var outs []swayOutput
	return outs, json.Unmarshal(b, &outs)
}

func primary(outs []swayOutput) (swayOutput, bool) {
	for _, o := range outs {
		if o.Active {
			return o, true
		}
	}
	return swayOutput{}, false
}

// Get describes the TV and the modes it offers.
func Get(ctx context.Context) (Status, error) {
	st := Status{Modes: []Mode{}}
	outs, err := outputs(ctx)
	if err != nil {
		return st, err
	}
	o, ok := primary(outs)
	if !ok {
		return st, nil
	}
	st.Available, st.Output = true, o.Name
	st.Screen = strings.TrimSpace(strings.TrimSpace(o.Make) + " " + strings.TrimSpace(o.Model))
	if st.Screen == "Unknown Unknown" || st.Screen == "" {
		st.Screen = o.Name
	}
	st.Modes = Modes(o)
	st.Current = modeID(o.CurrentMode.Width, o.CurrentMode.Height, float64(o.CurrentMode.Refresh)/1000)
	return st, nil
}

var modeRe = regexp.MustCompile(`^(\d{3,5})x(\d{3,5})@(\d{2,3}(?:\.\d+)?)$`)

// Best is the mode "Automatic" means: the TV's preferred mode, or else its largest at the
// highest refresh rate up to 60 Hz (TV content is 24–60 fps).
func Best(o swayOutput) (swayMode, bool) {
	for _, m := range o.Modes {
		if m.Preferred {
			return m, true
		}
	}
	// Sway doesn't mark the TV's preferred mode, but the kernel lists it first. Use its
	// size at the best refresh rate up to 60 Hz (TVs prefer 4K, sometimes only at 30 Hz).
	if w, h := preferredSize(o.Name); w > 0 {
		var best swayMode
		for _, m := range o.Modes {
			if m.Width == w && m.Height == h && betterRefresh(m.Refresh, best.Refresh) {
				best = m
			}
		}
		if best.Width > 0 {
			return best, true
		}
	}
	var best swayMode
	for _, m := range o.Modes {
		if m.Refresh > 60500 {
			continue
		}
		if m.Width*m.Height > best.Width*best.Height || (m.Width*m.Height == best.Width*best.Height && m.Refresh > best.Refresh) {
			best = m
		}
	}
	return best, best.Width > 0
}

// Set switches to mode ("WxH@Hz"), or to the automatic choice when mode is "".
func Set(ctx context.Context, mode string) error {
	outs, err := outputs(ctx)
	if err != nil {
		return err
	}
	o, ok := primary(outs)
	if !ok {
		return fmt.Errorf("no screen connected")
	}
	var w, h int
	var hz float64
	if mode == "" {
		m, ok := Best(o)
		if !ok {
			return fmt.Errorf("the TV didn't list any modes")
		}
		w, h, hz = m.Width, m.Height, float64(m.Refresh)/1000
	} else {
		p := modeRe.FindStringSubmatch(mode)
		if p == nil {
			return fmt.Errorf("invalid mode %q", mode)
		}
		w, _ = strconv.Atoi(p[1])
		h, _ = strconv.Atoi(p[2])
		hz, _ = strconv.ParseFloat(p[3], 64)
		found := false
		for _, m := range Modes(o) {
			if m.ID == mode {
				found, hz = true, m.Refresh
			}
		}
		if !found {
			return fmt.Errorf("this TV doesn't offer %s", Label(w, h, hz))
		}
	}
	scale := math.Max(1, float64(h)/1080)
	_, err = swaymsg(ctx, "output", o.Name, "mode", fmt.Sprintf("%dx%d@%.3fHz", w, h, hz), "scale", strconv.FormatFloat(scale, 'f', 3, 64))
	return err
}

// betterRefresh: the highest rate up to 60 Hz, else the lowest above it (0 = none yet).
func betterRefresh(r, cur int) bool {
	if cur == 0 {
		return true
	}
	if ok, curOK := r <= 60500, cur <= 60500; ok != curOK {
		return ok
	} else if ok {
		return r > cur
	}
	return r < cur
}

// preferredSize reads the screen's preferred resolution: the first line of the kernel's
// mode list for that connector (/sys/class/drm/card0-HDMI-A-1/modes → "3840x2160").
var preferredSize = func(output string) (w, h int) {
	files, _ := filepath.Glob("/sys/class/drm/card*-" + output + "/modes")
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		line, _, _ := strings.Cut(string(b), "\n")
		if _, err := fmt.Sscanf(strings.TrimRight(line, "i"), "%dx%d", &w, &h); err == nil {
			return w, h
		}
	}
	return 0, 0
}

// ---------- matching the video ----------

// RateFor picks the mode that shows a video of fps frames per second without judder: the
// current resolution at a refresh rate that's a whole multiple of fps (24 → 24 Hz, else
// 48, 120…; 25 → 50 Hz). ok is false when the current mode already fits (60 Hz for a
// 30 fps video) or the TV offers nothing better.
func RateFor(o swayOutput, fps float64) (swayMode, bool) {
	if fps < 10 || fps > 121 {
		return swayMode{}, false
	}
	cur := o.CurrentMode
	if fits(float64(cur.Refresh)/1000, fps, 0.0005) {
		return swayMode{}, false
	}
	var best swayMode
	bestScore := math.Inf(1)
	for _, m := range o.Modes {
		if m.Width != cur.Width || m.Height != cur.Height {
			continue
		}
		hz := float64(m.Refresh) / 1000
		for _, tol := range []float64{0.0005, 0.002} { // exact (23.976 Hz), else near (24 Hz)
			if !fits(hz, fps, tol) {
				continue
			}
			// Prefer exact over near, then the lowest multiple (fewest repeated frames).
			score := math.Round(hz/fps) + map[float64]float64{0.0005: 0, 0.002: 100}[tol]
			if score < bestScore {
				best, bestScore = m, score
			}
			break
		}
	}
	return best, best.Width > 0
}

// fits: hz is a whole multiple of fps, within tol (a fraction).
func fits(hz, fps, tol float64) bool {
	n := math.Round(hz / fps)
	return n >= 1 && math.Abs(hz-n*fps)/hz <= tol
}

// MatchVideo switches the TV to suit a video (refresh rate for fps; HDR when hdr is true and
// the system supports it) and returns what puts things back. Errors leave the TV as it was.
func MatchVideo(ctx context.Context, fps float64, rate, hdr bool) (restore func(), changed string) {
	restore = func() {}
	outs, err := outputs(ctx)
	if err != nil {
		return
	}
	o, ok := primary(outs)
	if !ok {
		return
	}
	var undo []func()
	if rate {
		if m, ok := RateFor(o, fps); ok {
			cur := o.CurrentMode
			if setMode(ctx, o.Name, m.Width, m.Height, float64(m.Refresh)/1000) == nil {
				changed = Label(m.Width, m.Height, float64(m.Refresh)/1000)
				undo = append(undo, func() {
					_ = setMode(context.Background(), o.Name, cur.Width, cur.Height, float64(cur.Refresh)/1000)
				})
			}
		}
	}
	if hdr {
		// sway 1.11+ ("output … hdr on"); older sway refuses and mpv tone-maps instead.
		if _, err := swaymsg(ctx, "output", o.Name, "hdr", "on"); err == nil {
			changed = strings.TrimPrefix(changed+" · HDR", " · ")
			undo = append(undo, func() { _, _ = swaymsg(context.Background(), "output", o.Name, "hdr", "off") })
		}
	}
	return func() {
		for i := len(undo) - 1; i >= 0; i-- {
			undo[i]()
		}
	}, changed
}

func setMode(ctx context.Context, output string, w, h int, hz float64) error {
	scale := math.Max(1, float64(h)/1080)
	_, err := swaymsg(ctx, "output", output, "mode", fmt.Sprintf("%dx%d@%.3fHz", w, h, hz), "scale", strconv.FormatFloat(scale, 'f', 3, 64))
	return err
}
