// Package audio picks the sound output (HDMI, optical, headphones, Bluetooth…) and sets the
// volume through PipeWire, using its own command-line tools (pw-dump, wpctl).
package audio

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Output is one place sound can go. Choosing it switches the sound card to that output
// ("profile") if needed and makes it the default.
type Output struct {
	ID      string `json:"id"` // "<device id>:<profile index>"
	Name    string `json:"name"`
	Detail  string `json:"detail,omitempty"`
	Current bool   `json:"current"`
}

type Status struct {
	Available bool     `json:"available"`
	Outputs   []Output `json:"outputs"`
	Volume    int      `json:"volume"` // 0-100
	Muted     bool     `json:"muted"`
	// The HDMI TV or receiver and the surround formats it decodes (ac3, eac3, dts, …).
	Receiver string   `json:"receiver,omitempty"`
	Codecs   []string `json:"codecs"`
}

func run(ctx context.Context, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return out, nil
}

// Available reports whether PipeWire's tools are installed.
func Available() bool {
	_, e1 := exec.LookPath("wpctl")
	_, e2 := exec.LookPath("pw-dump")
	return e1 == nil && e2 == nil
}

// --- pw-dump ---

type pwObject struct {
	ID   int    `json:"id"`
	Type string `json:"type"`
	Info *struct {
		Props  map[string]any             `json:"props"`
		Params map[string]json.RawMessage `json:"params"`
	} `json:"info"`
	Props    map[string]any `json:"props"` // metadata objects
	Metadata []struct {
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
	} `json:"metadata"`
}

type profile struct {
	Index       int    `json:"index"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Available   string `json:"available"`
	Classes     []any  `json:"classes"`
}

func prop(m map[string]any, k string) string {
	if m == nil {
		return ""
	}
	switch v := m[k].(type) {
	case string:
		return v
	case float64:
		return strconv.Itoa(int(v))
	}
	return ""
}

// produces reports which media classes a profile creates ("Audio/Sink", "Audio/Source").
// pw-dump lists them as [count, "Audio/Sink", n, "card.profile.devices", [...], ...].
func produces(p profile) (sink, source bool) {
	for _, c := range p.Classes {
		arr, ok := c.([]any)
		if !ok || len(arr) == 0 {
			continue
		}
		switch arr[0] {
		case "Audio/Sink":
			sink = true
		case "Audio/Source":
			source = true
		}
	}
	return
}

type snapshot struct {
	devices     []pwObject
	sinks       []pwObject
	defaultSink string // node.name
}

func dump(ctx context.Context) (snapshot, error) {
	var snap snapshot
	out, err := run(ctx, "pw-dump")
	if err != nil {
		return snap, err
	}
	var objs []pwObject
	if err := json.Unmarshal(out, &objs); err != nil {
		return snap, fmt.Errorf("pw-dump: %w", err)
	}
	for _, o := range objs {
		if o.Type == "PipeWire:Interface:Metadata" && prop(o.Props, "metadata.name") == "default" {
			for _, m := range o.Metadata {
				if m.Key == "default.audio.sink" {
					var v struct{ Name string }
					_ = json.Unmarshal(m.Value, &v)
					snap.defaultSink = v.Name
				}
			}
			continue
		}
		if o.Info == nil {
			continue
		}
		switch prop(o.Info.Props, "media.class") {
		case "Audio/Device":
			snap.devices = append(snap.devices, o)
		case "Audio/Sink":
			snap.sinks = append(snap.sinks, o)
		}
	}
	return snap, nil
}

func profiles(d pwObject, key string) []profile {
	var ps []profile
	if raw, ok := d.Info.Params[key]; ok {
		_ = json.Unmarshal(raw, &ps)
	}
	return ps
}

var noise = regexp.MustCompile(`(?i)\s*(output|audio controller|hd audio controller|high definition audio controller)\s*$`)

// friendly turns ALSA's names into what people call the thing.
func friendly(device, prof, bus string) (name, detail string) {
	// "Analog Stereo Duplex" / "… Output + … Input": name it by its output side.
	if i := strings.Index(prof, " + "); i > 0 {
		prof = prof[:i]
	}
	prof = strings.Replace(prof, " Duplex", "", 1)
	p := strings.TrimSpace(noise.ReplaceAllString(prof, ""))
	d := strings.TrimSpace(noise.ReplaceAllString(device, ""))
	switch {
	case bus == "bluetooth":
		return d, "Bluetooth"
	case bus == "usb":
		if strings.Contains(p, "IEC958") {
			return d + " · digital out", "USB"
		}
		return d, "USB"
	case strings.Contains(p, "HDMI"):
		// "Digital Stereo (HDMI 2)" → "TV (HDMI 2)"; surround variants keep their channel count.
		port := "HDMI"
		if m := regexp.MustCompile(`\((HDMI[^)]*)\)`).FindStringSubmatch(p); m != nil {
			port = m[1]
		}
		kind := ""
		if strings.Contains(p, "5.1") {
			kind = " · 5.1 surround"
		} else if strings.Contains(p, "7.1") {
			kind = " · 7.1 surround"
		}
		return "TV or receiver (" + port + ")" + kind, d
	case strings.Contains(p, "IEC958"):
		return "Optical / digital out", d
	case strings.Contains(p, "Analog"):
		if strings.Contains(p, "Surround") {
			return "Speakers · " + strings.TrimPrefix(p, "Analog "), d
		}
		return "Headphones / speakers (analog)", d
	}
	return d, p
}

// Get lists the outputs and the current volume.
func Get(ctx context.Context) (Status, error) {
	st := Status{Outputs: []Output{}}
	if !Available() {
		return st, nil
	}
	snap, err := dump(ctx)
	if err != nil {
		return st, err
	}
	st.Available = true

	// The device behind the default sink, and which profile it's on.
	curDev := ""
	for _, s := range snap.sinks {
		if prop(s.Info.Props, "node.name") == snap.defaultSink {
			curDev = prop(s.Info.Props, "device.id")
		}
	}
	seen := map[string]int{} // device|name → index, so one card doesn't list "Optical" twice
	for _, d := range snap.devices {
		devID := strconv.Itoa(d.ID)
		active := -1
		if a := profiles(d, "Profile"); len(a) > 0 {
			active = a[0].Index
		}
		bus := prop(d.Info.Props, "device.bus")
		desc := prop(d.Info.Props, "device.description")
		for _, p := range profiles(d, "EnumProfile") {
			sink, source := produces(p)
			current := devID == curDev && p.Index == active
			// Output-only choices: no "duplex" (those also grab a microphone), no pro-audio,
			// except the one in use right now.
			if !current && (!sink || source || p.Available == "no" || p.Name == "pro-audio") {
				continue
			}
			name, detail := friendly(desc, p.Description, bus)
			key := devID + "|" + name
			if i, dup := seen[key]; dup {
				if current {
					st.Outputs[i].ID, st.Outputs[i].Current = devID+":"+strconv.Itoa(p.Index), true
				}
				continue
			}
			seen[key] = len(st.Outputs)
			st.Outputs = append(st.Outputs, Output{
				ID: devID + ":" + strconv.Itoa(p.Index), Name: name, Detail: detail, Current: current,
			})
		}
	}
	// Sinks without a card (e.g. a virtual output) still deserve a row.
	known := map[string]bool{}
	for _, d := range snap.devices {
		known[strconv.Itoa(d.ID)] = true
	}
	for _, s := range snap.sinks {
		if dev := prop(s.Info.Props, "device.id"); dev == "" || !known[dev] {
			st.Outputs = append(st.Outputs, Output{
				ID: "sink:" + strconv.Itoa(s.ID), Name: prop(s.Info.Props, "node.description"),
				Current: prop(s.Info.Props, "node.name") == snap.defaultSink,
			})
		}
	}
	sort.SliceStable(st.Outputs, func(i, j int) bool { return st.Outputs[i].Current && !st.Outputs[j].Current })
	st.Volume, st.Muted = volume(ctx)
	return st, nil
}

// ParseVolume reads `wpctl get-volume` output: "Volume: 0.40" or "Volume: 0.40 [MUTED]".
func ParseVolume(s string) (int, bool) {
	f := strings.Fields(s)
	if len(f) < 2 {
		return 0, false
	}
	v, _ := strconv.ParseFloat(f[1], 64)
	return int(v*100 + 0.5), strings.Contains(s, "[MUTED]")
}

func volume(ctx context.Context) (int, bool) {
	out, err := run(ctx, "wpctl", "get-volume", "@DEFAULT_AUDIO_SINK@")
	if err != nil {
		return 0, false
	}
	return ParseVolume(string(out))
}

// Select makes an output the default, switching its card's profile first.
func Select(ctx context.Context, id string) error {
	if sink, ok := strings.CutPrefix(id, "sink:"); ok {
		_, err := run(ctx, "wpctl", "set-default", sink)
		return err
	}
	dev, idx, ok := strings.Cut(id, ":")
	if !ok {
		return fmt.Errorf("unknown output")
	}
	if _, err := strconv.Atoi(dev); err != nil {
		return fmt.Errorf("unknown output")
	}
	if _, err := strconv.Atoi(idx); err != nil {
		return fmt.Errorf("unknown output")
	}
	if _, err := run(ctx, "wpctl", "set-profile", dev, idx); err != nil {
		return err
	}
	// The card's new sink appears a moment later.
	for i := 0; i < 20; i++ {
		snap, err := dump(ctx)
		if err == nil {
			for _, s := range snap.sinks {
				if prop(s.Info.Props, "device.id") == dev {
					_, err := run(ctx, "wpctl", "set-default", strconv.Itoa(s.ID))
					return err
				}
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	return fmt.Errorf("that output didn't come up")
}

// SetVolume sets the default output's volume (0-100).
func SetVolume(ctx context.Context, pct int) error {
	pct = max(0, min(100, pct))
	if _, err := run(ctx, "wpctl", "set-mute", "@DEFAULT_AUDIO_SINK@", "0"); err != nil {
		return err
	}
	_, err := run(ctx, "wpctl", "set-volume", "@DEFAULT_AUDIO_SINK@", fmt.Sprintf("%.2f", float64(pct)/100))
	return err
}

// SetMute mutes or unmutes the default output.
func SetMute(ctx context.Context, muted bool) error {
	v := "0"
	if muted {
		v = "1"
	}
	_, err := run(ctx, "wpctl", "set-mute", "@DEFAULT_AUDIO_SINK@", v)
	return err
}
