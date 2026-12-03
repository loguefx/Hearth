package input

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// FindEventDevice returns /dev/input/eventN for the first input device whose name matches.
func FindEventDevice(name string) (string, bool) {
	f, err := os.Open("/proc/bus/input/devices")
	if err != nil {
		return "", false
	}
	defer f.Close()
	var cur string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "N: Name="):
			cur = strings.Trim(strings.TrimPrefix(line, "N: Name="), `"`)
		case strings.HasPrefix(line, "H: Handlers=") && cur == name:
			for _, h := range strings.Fields(strings.TrimPrefix(line, "H: Handlers=")) {
				if strings.HasPrefix(h, "event") {
					return filepath.Join("/dev/input", h), true
				}
			}
		case line == "":
			cur = ""
		}
	}
	return "", false
}

// ReadKeys grabs an input device exclusively and calls onKey for every press and repeat.
// The grab stops the compositor from also seeing these keys, so each press acts once.
func ReadKeys(ctx context.Context, path string, onKey func(code int)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := ioctl(f.Fd(), eviocGrab, 1); err != nil {
		return err
	}
	go func() { <-ctx.Done(); f.Close() }()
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
		val := int32(binary.LittleEndian.Uint32(buf[20:]))
		if typ == evKey && (val == 1 || val == 2) {
			onKey(int(code))
		}
	}
}
