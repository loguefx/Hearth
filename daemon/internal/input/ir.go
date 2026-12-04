package input

// Infrared remotes. Linux's IR receivers (USB "MCE" receivers, the IR window on many mini
// PCs, a receiver on a Raspberry Pi's GPIO) decode a remote's signal into a scancode, then
// look it up in a keymap that only knows one remote. Hearth learns the buttons of the remote
// you have (press each one once) and puts them in the keymap, so they arrive as ordinary
// keys (arrows, Enter, Back, Home…) everywhere.

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

const (
	evMsc   = 0x04
	mscScan = 0x04
	// EVIOCSKEYCODE_V2: _IOW('E', 0x04, struct input_keymap_entry) (40 bytes).
	eviocSKeycodeV2 = 0x40284504
)

// IRReceiver is one receiver: /sys/class/rc/rcN and its input device.
type IRReceiver struct {
	ID    string `json:"id"`   // rc0
	Name  string `json:"name"` // "Media Center Ed. eHome Infrared Remote Transceiver"
	Event string `json:"-"`    // /dev/input/event5
}

// rcRoot is /sys/class/rc (a variable for tests).
var rcRoot = "/sys/class/rc"

// IRReceivers lists the IR receivers present.
func IRReceivers() []IRReceiver {
	var out []IRReceiver
	dirs, _ := filepath.Glob(filepath.Join(rcRoot, "rc*"))
	for _, d := range dirs {
		evs, _ := filepath.Glob(filepath.Join(d, "input*", "event*"))
		if len(evs) == 0 {
			continue
		}
		name, _ := os.ReadFile(filepath.Join(filepath.Dir(evs[0]), "name"))
		out = append(out, IRReceiver{ID: filepath.Base(d), Name: strings.TrimSpace(string(name)),
			Event: filepath.Join("/dev/input", filepath.Base(evs[0]))})
	}
	return out
}

// ReadScancodes grabs the receiver and reports each button press's scancode (a held button
// repeats the same code; those within 300 ms are left out) until ctx ends.
func ReadScancodes(ctx context.Context, event string, onScan func(code uint32)) error {
	f, err := os.Open(event)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := ioctl(f.Fd(), eviocGrab, 1); err != nil {
		return err
	}
	go func() { <-ctx.Done(); f.Close() }()
	var last uint32
	var lastAt time.Time
	buf := make([]byte, inputEventSz)
	for {
		if _, err := io.ReadFull(f, buf); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		typ := binary.LittleEndian.Uint16(buf[16:])
		code := binary.LittleEndian.Uint16(buf[18:])
		val := binary.LittleEndian.Uint32(buf[20:])
		if typ != evMsc || code != mscScan {
			continue
		}
		now := time.Now()
		if val == last && now.Sub(lastAt) < 300*time.Millisecond {
			lastAt = now
			continue
		}
		last, lastAt = val, now
		onScan(val)
	}
}

// keymapEntry is struct input_keymap_entry.
type keymapEntry struct {
	Flags    uint8
	Len      uint8
	Index    uint16
	Keycode  uint32
	Scancode [32]byte
}

// SetKeycode makes the receiver turn scancode into key.
func SetKeycode(event string, scancode uint32, key int) error {
	f, err := os.OpenFile(event, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	e := keymapEntry{Len: 4, Keycode: uint32(key)}
	binary.LittleEndian.PutUint32(e.Scancode[:], scancode)
	return ioctl(f.Fd(), eviocSKeycodeV2, uintptr(unsafe.Pointer(&e)))
}

// IRKeys are the buttons Hearth learns, in the order it asks for them, and the key each
// becomes.
var IRKeys = []struct {
	Action string
	Key    int
}{
	{"up", KEY_UP}, {"down", KEY_DOWN}, {"left", KEY_LEFT}, {"right", KEY_RIGHT}, {"ok", KEY_ENTER},
	{"back", KEY_BACK}, {"home", KEY_HOMEPAGE}, {"menu", KEY_MENU}, {"playpause", KEY_PLAYPAUSE},
	{"volup", KEY_VOLUMEUP}, {"voldown", KEY_VOLUMEDOWN}, {"mute", KEY_MUTE}, {"power", KEY_POWER},
	{"rewind", KEY_REWIND}, {"forward", KEY_FASTFORWARD},
}

// IRKey is the key for an action ("up" → KEY_UP).
func IRKey(action string) (int, bool) {
	for _, k := range IRKeys {
		if k.Action == action {
			return k.Key, true
		}
	}
	return 0, false
}

// ApplyIRMap puts a learned map (scancode → action) in every receiver's keymap.
func ApplyIRMap(m map[uint32]string) error {
	var errs []error
	for _, r := range IRReceivers() {
		for code, action := range m {
			if key, ok := IRKey(action); ok {
				if err := SetKeycode(r.Event, code, key); err != nil {
					errs = append(errs, err)
					break
				}
			}
		}
	}
	return errors.Join(errs...)
}
