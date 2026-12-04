// Package bluetooth pairs remotes, game controllers, headphones and speakers through BlueZ
// (bluetoothctl). Pairing uses "just works" (no PIN), which is what remotes and audio
// devices use.
package bluetooth

import (
	"bufio"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Device struct {
	Address   string `json:"address"`
	Name      string `json:"name"`
	Kind      string `json:"kind"` // audio | remote | keyboard | gamepad | phone | other
	Paired    bool   `json:"paired"`
	Connected bool   `json:"connected"`
	Battery   int    `json:"battery,omitempty"` // percent, 0 = unknown
}

type Status struct {
	Available bool     `json:"available"` // a Bluetooth adapter is present
	Powered   bool     `json:"powered"`
	Scanning  bool     `json:"scanning"`
	Devices   []Device `json:"devices"`
	Message   string   `json:"message,omitempty"`
}

var (
	mu       sync.Mutex
	scanning bool
)

func ctl(ctx context.Context, timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "bluetoothctl", args...).CombinedOutput()
	s := stripANSI(string(out))
	if err != nil && ctx.Err() == nil {
		return s, fmt.Errorf("%s", lastLine(s, err.Error()))
	}
	return s, nil
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]|\x01|\x02`)

func stripANSI(s string) string { return ansi.ReplaceAllString(s, "") }

func lastLine(s, fallback string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return fallback
}

// Installed reports whether BlueZ's tools are on the system.
func Installed() bool { _, err := exec.LookPath("bluetoothctl"); return err == nil }

// ParseShow reads `bluetoothctl show`.
func ParseShow(s string) (available, powered, discovering bool) {
	if !strings.Contains(s, "Controller ") || strings.Contains(s, "No default controller") {
		return false, false, false
	}
	return true, field(s, "Powered") == "yes", field(s, "Discovering") == "yes"
}

func field(s, key string) string {
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if v, ok := strings.CutPrefix(l, key+":"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

var devLine = regexp.MustCompile(`(?m)^\s*Device ([0-9A-F]{2}(?::[0-9A-F]{2}){5}) (.*)$`)

// ParseDevices reads `bluetoothctl devices`: address → name.
func ParseDevices(s string) map[string]string {
	m := map[string]string{}
	for _, g := range devLine.FindAllStringSubmatch(s, -1) {
		m[g[1]] = strings.TrimSpace(g[2])
	}
	return m
}

var battery = regexp.MustCompile(`\((\d+)\)`)

// ParseInfo reads `bluetoothctl info <address>`.
func ParseInfo(addr, s string) Device {
	d := Device{Address: addr, Name: field(s, "Name"), Paired: field(s, "Paired") == "yes", Connected: field(s, "Connected") == "yes"}
	if d.Name == "" {
		d.Name = field(s, "Alias")
	}
	if b := battery.FindStringSubmatch(field(s, "Battery Percentage")); b != nil {
		d.Battery, _ = strconv.Atoi(b[1])
	}
	d.Kind = kind(field(s, "Icon"), d.Name)
	return d
}

func kind(icon, name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.HasPrefix(icon, "audio"), strings.Contains(n, "buds"), strings.Contains(n, "headphone"), strings.Contains(n, "speaker"), strings.Contains(n, "soundbar"):
		return "audio"
	case icon == "input-gaming", strings.Contains(n, "controller"), strings.Contains(n, "gamepad"):
		return "gamepad"
	case icon == "input-keyboard":
		if strings.Contains(n, "remote") {
			return "remote"
		}
		return "keyboard"
	case strings.HasPrefix(icon, "input"), strings.Contains(n, "remote"):
		return "remote"
	case icon == "phone":
		return "phone"
	}
	return "other"
}

// A name that is just the address (or empty) is a device that never said what it is.
var addrish = regexp.MustCompile(`^([0-9A-F]{2}[-:]){5}[0-9A-F]{2}$`)

// Get lists paired devices first, then ones found nearby.
func Get(ctx context.Context) (Status, error) {
	st := Status{Devices: []Device{}}
	if !Installed() {
		st.Message = "Bluetooth isn't installed on this system."
		return st, nil
	}
	show, err := ctl(ctx, 5*time.Second, "show")
	if err != nil && !strings.Contains(show, "No default controller") {
		st.Message = err.Error()
		return st, nil
	}
	st.Available, st.Powered, _ = ParseShow(show)
	mu.Lock()
	st.Scanning = scanning
	mu.Unlock()
	if !st.Available {
		st.Message = "No Bluetooth adapter found. Plug in a USB Bluetooth adapter to pair remotes and headphones."
		return st, nil
	}
	list, _ := ctl(ctx, 5*time.Second, "devices")
	for addr, name := range ParseDevices(list) {
		info, err := ctl(ctx, 5*time.Second, "info", addr)
		if err != nil {
			continue
		}
		d := ParseInfo(addr, info)
		if d.Name == "" {
			d.Name = name
		}
		if !d.Paired && (d.Name == "" || addrish.MatchString(d.Name)) {
			continue
		}
		st.Devices = append(st.Devices, d)
	}
	sort.Slice(st.Devices, func(i, j int) bool {
		a, b := st.Devices[i], st.Devices[j]
		if a.Paired != b.Paired {
			return a.Paired
		}
		if a.Connected != b.Connected {
			return a.Connected
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return st, nil
}

// SetPower turns the adapter on or off.
func SetPower(ctx context.Context, on bool) error {
	v := "off"
	if on {
		v = "on"
	}
	_, err := ctl(ctx, 10*time.Second, "power", v)
	return err
}

// Scan looks for nearby devices for a while, in the background. Devices in pairing mode
// show up in Get as they're found.
func Scan(seconds int) {
	mu.Lock()
	if scanning {
		mu.Unlock()
		return
	}
	scanning = true
	mu.Unlock()
	go func() {
		defer func() { mu.Lock(); scanning = false; mu.Unlock() }()
		_, _ = ctl(context.Background(), 10*time.Second, "power", "on")
		_, _ = ctl(context.Background(), time.Duration(seconds+5)*time.Second, "--timeout", strconv.Itoa(seconds), "scan", "on")
	}()
}

var addrRe = regexp.MustCompile(`^[0-9A-F]{2}(:[0-9A-F]{2}){5}$`)

func check(addr string) error {
	if !addrRe.MatchString(addr) {
		return fmt.Errorf("invalid device address")
	}
	return nil
}

// Pair pairs, trusts (so it reconnects by itself) and connects a device.
func Pair(ctx context.Context, addr string) error {
	if err := check(addr); err != nil {
		return err
	}
	out, err := ctl(ctx, 40*time.Second, "--agent", "NoInputNoOutput", "pair", addr)
	if err != nil && !strings.Contains(out, "AlreadyExists") {
		return friendly(err, out)
	}
	if _, err := ctl(ctx, 10*time.Second, "trust", addr); err != nil {
		return err
	}
	if out, err := ctl(ctx, 20*time.Second, "connect", addr); err != nil {
		return friendly(err, out)
	}
	return nil
}

// Connect reconnects a paired device; Disconnect lets it go without forgetting it.
func Connect(ctx context.Context, addr string) error {
	if err := check(addr); err != nil {
		return err
	}
	out, err := ctl(ctx, 20*time.Second, "connect", addr)
	if err != nil {
		return friendly(err, out)
	}
	return nil
}

func Disconnect(ctx context.Context, addr string) error {
	if err := check(addr); err != nil {
		return err
	}
	_, err := ctl(ctx, 10*time.Second, "disconnect", addr)
	return err
}

// Forget removes the pairing.
func Forget(ctx context.Context, addr string) error {
	if err := check(addr); err != nil {
		return err
	}
	_, err := ctl(ctx, 10*time.Second, "remove", addr)
	return err
}

func friendly(err error, out string) error {
	switch {
	case strings.Contains(out, "AuthenticationFailed"), strings.Contains(out, "AuthenticationCanceled"):
		return fmt.Errorf("pairing was refused. Put the device in pairing mode and try again")
	case strings.Contains(out, "ConnectionAttemptFailed"), strings.Contains(out, "Page Timeout"), strings.Contains(out, "not available"):
		return fmt.Errorf("couldn't reach it. Make sure it's on, nearby and in pairing mode")
	case strings.Contains(out, "AuthenticationRejected"):
		return fmt.Errorf("this device needs a PIN, which Hearth can't enter yet")
	}
	return err
}
