package input

// Game controllers (Xbox, PlayStation, Switch Pro, 8BitDo…) as remotes: D-pad or left stick
// to move, A = OK, B = Back, and so on. hearthd reads them itself, so they work everywhere:
// Hearth's screens, the player and web apps. Devices aren't grabbed: pages that support
// controllers natively (YouTube's TV interface) still see them.

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

// Linux gamepad codes (linux/input-event-codes.h).
const (
	evAbs = 0x03

	btnSouth  = 0x130 // A (Xbox) / Cross
	btnEast   = 0x131 // B / Circle
	btnNorth  = 0x133 // X on Xbox pads (Linux names it by position)
	btnWest   = 0x134 // Y
	btnTL     = 0x136
	btnTR     = 0x137
	btnSelect = 0x13a // View / Share / −
	btnStart  = 0x13b // Menu / Options / +
	btnMode   = 0x13c // Xbox / PS / Home
	btnDUp    = 0x220
	btnDDown  = 0x221
	btnDLeft  = 0x222
	btnDRight = 0x223

	absX     = 0x00
	absY     = 0x01
	absHat0X = 0x10
	absHat0Y = 0x11
)

var padButtons = map[int]string{
	btnSouth: "ok", btnEast: "back", btnNorth: "playpause", btnWest: "menu",
	btnTL: "rewind", btnTR: "forward", btnSelect: "back", btnStart: "menu", btnMode: "home",
	btnDUp: "up", btnDDown: "down", btnDLeft: "left", btnDRight: "right",
}

// Gamepad turns raw controller events into remote actions, with key-like repeat for a held
// direction (slow at first, then faster).
type Gamepad struct {
	// Stick ranges (from the device); centre and dead zone are derived from them.
	XMin, XMax, YMin, YMax int32

	stickX, stickY int // -1, 0, 1 after the dead zone
	hatX, hatY     int // -1, 0, 1
	dpad           [4]bool
	held           string // direction held now
	since, last    time.Time
}

// Direction currently held by D-pad, hat or stick ("" for none).
func (g *Gamepad) direction() string {
	switch {
	case g.dpad[0] || g.hatY < 0 || g.stickY < 0:
		return "up"
	case g.dpad[1] || g.hatY > 0 || g.stickY > 0:
		return "down"
	case g.dpad[2] || g.hatX < 0 || g.stickX < 0:
		return "left"
	case g.dpad[3] || g.hatX > 0 || g.stickX > 0:
		return "right"
	}
	return ""
}

// axis maps a stick value to -1/0/1 with a generous dead zone (sticks rest off-centre).
func axis(v, lo, hi int32) int {
	if hi <= lo {
		return 0
	}
	mid, half := (lo+hi)/2, (hi-lo)/2
	switch d := v - mid; {
	case d < -half*6/10:
		return -1
	case d > half*6/10:
		return 1
	}
	return 0
}

// Feed takes one input event and returns the actions it causes (a new direction starts
// moving at once; holding it repeats through Tick).
func (g *Gamepad) Feed(typ, code uint16, val int32, now time.Time) []string {
	var out []string
	switch typ {
	case evKey:
		if a, ok := padButtons[int(code)]; ok {
			if code >= btnDUp && code <= btnDRight {
				g.dpad[code-btnDUp] = val != 0
			} else if val == 1 {
				out = append(out, a)
			}
		}
	case evAbs:
		switch code {
		case absHat0X:
			g.hatX = int(max(-1, min(1, val)))
		case absHat0Y:
			g.hatY = int(max(-1, min(1, val)))
		case absX:
			g.stickX = axis(val, g.XMin, g.XMax)
		case absY:
			g.stickY = axis(val, g.YMin, g.YMax)
		}
	}
	if d := g.direction(); d != g.held {
		g.held, g.since, g.last = d, now, now
		if d != "" {
			out = append(out, d)
		}
	}
	return out
}

// Tick returns a repeat of the held direction when it's due: after 400 ms, then every
// 150 ms, and every 60 ms once held for 1.5 s.
func (g *Gamepad) Tick(now time.Time) string {
	if g.held == "" {
		return ""
	}
	held := now.Sub(g.since)
	every := 150 * time.Millisecond
	switch {
	case held < 400*time.Millisecond:
		return ""
	case held > 1500*time.Millisecond:
		every = 60 * time.Millisecond
	}
	if now.Sub(g.last) < every {
		return ""
	}
	g.last = now
	return g.held
}

// Gamepads lists the event devices of connected controllers (those with a joystick node).
func Gamepads() map[string]string {
	out := map[string]string{}
	f, err := os.Open("/proc/bus/input/devices")
	if err != nil {
		return out
	}
	defer f.Close()
	var name string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "N: Name="):
			name = strings.Trim(strings.TrimPrefix(line, "N: Name="), `"`)
		case strings.HasPrefix(line, "H: Handlers="):
			hs := strings.Fields(strings.TrimPrefix(line, "H: Handlers="))
			js, ev := false, ""
			for _, h := range hs {
				if strings.HasPrefix(h, "js") {
					js = true
				}
				if strings.HasPrefix(h, "event") {
					ev = filepath.Join("/dev/input", h)
				}
			}
			// Motion sensors and touchpads of PlayStation pads are separate "js" devices
			// without buttons; they never send key events, so reading them is harmless.
			if js && ev != "" {
				out[ev] = name
			}
		case line == "":
			name = ""
		}
	}
	return out
}

// absRange reads an axis's min/max (EVIOCGABS).
func absRange(fd uintptr, code int) (int32, int32) {
	var info [6]int32 // value, minimum, maximum, fuzz, flat, resolution
	req := uintptr(2<<30) | unsafe.Sizeof(info)<<16 | uintptr('E')<<8 | uintptr(0x40+code)
	if err := ioctl(fd, req, uintptr(unsafe.Pointer(&info))); err != nil {
		return 0, 0
	}
	return info[1], info[2]
}

// ReadGamepad reads one controller until it disconnects, calling onAction for each action.
func ReadGamepad(ctx context.Context, path string, onAction func(string)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	g := &Gamepad{}
	g.XMin, g.XMax = absRange(f.Fd(), absX)
	g.YMin, g.YMax = absRange(f.Fd(), absY)

	type ev struct {
		typ, code uint16
		val       int32
	}
	evs := make(chan ev, 64)
	errc := make(chan error, 1)
	go func() {
		buf := make([]byte, inputEventSz)
		for {
			if _, err := io.ReadFull(f, buf); err != nil {
				errc <- err
				return
			}
			evs <- ev{binary.LittleEndian.Uint16(buf[16:]), binary.LittleEndian.Uint16(buf[18:]), int32(binary.LittleEndian.Uint32(buf[20:]))}
		}
	}()
	go func() { <-ctx.Done(); f.Close() }()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-errc:
			return err
		case e := <-evs:
			for _, a := range g.Feed(e.typ, e.code, e.val, time.Now()) {
				onAction(a)
			}
		case now := <-tick.C:
			if a := g.Tick(now); a != "" {
				onAction(a)
			}
		}
	}
}

// WatchGamepads reads every controller that is or becomes connected (Bluetooth ones come
// and go), calling onAction(action, controllerName).
func WatchGamepads(ctx context.Context, onAction func(action, name string), onConnect func(name string)) {
	active := map[string]bool{}
	done := make(chan string, 8)
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for {
		for path, name := range Gamepads() {
			if active[path] {
				continue
			}
			active[path] = true
			if onConnect != nil {
				onConnect(name)
			}
			go func(path, name string) {
				_ = ReadGamepad(ctx, path, func(a string) { onAction(a, name) })
				done <- path
			}(path, name)
		}
		select {
		case <-ctx.Done():
			return
		case p := <-done:
			delete(active, p)
		case <-t.C:
		}
	}
}
