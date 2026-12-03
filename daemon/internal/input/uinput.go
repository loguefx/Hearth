package input

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"sync"
	"time"
	"unsafe"

	"syscall"
)

const (
	evSyn = 0x00
	evKey = 0x01

	uiDevCreate  = 0x5501
	uiDevDestroy = 0x5502
	uiDevSetup   = 0x405c5503
	uiSetEvBit   = 0x40045564
	uiSetKeyBit  = 0x40045565
	eviocGrab    = 0x40044590
	busVirtual   = 0x06
	inputEventSz = 24 // struct input_event on 64-bit
)

// Keyboard is a virtual keyboard created through /dev/uinput.
// Keys it sends go to whichever window has focus (the shell, a browser app, or mpv).
type Keyboard struct {
	mu sync.Mutex
	f  *os.File
}

func NewKeyboard(name string) (*Keyboard, error) {
	f, err := os.OpenFile("/dev/uinput", os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	fd := f.Fd()
	if err := ioctl(fd, uiSetEvBit, evKey); err != nil {
		f.Close()
		return nil, err
	}
	for code := 1; code < 0x2ff; code++ {
		_ = ioctl(fd, uiSetKeyBit, uintptr(code))
	}
	// struct uinput_setup { struct input_id id; char name[80]; __u32 ff_effects_max; }
	var setup [92]byte
	binary.LittleEndian.PutUint16(setup[0:], busVirtual)
	binary.LittleEndian.PutUint16(setup[2:], 0x5342) // vendor "SB"
	binary.LittleEndian.PutUint16(setup[4:], 0x0001)
	binary.LittleEndian.PutUint16(setup[6:], 1)
	copy(setup[8:87], name)
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, uiDevSetup, uintptr(unsafe.Pointer(&setup[0]))); e != 0 {
		f.Close()
		return nil, fmt.Errorf("UI_DEV_SETUP: %w", e)
	}
	if err := ioctl(fd, uiDevCreate, 0); err != nil {
		f.Close()
		return nil, err
	}
	time.Sleep(200 * time.Millisecond) // let the compositor pick up the new device
	return &Keyboard{f: f}, nil
}

func (k *Keyboard) Close() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	_ = ioctl(k.f.Fd(), uiDevDestroy, 0)
	return k.f.Close()
}

// Tap presses and releases a key.
func (k *Keyboard) Tap(code int) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.write(keystroke{code: code})
}

// Type types ASCII text using a US layout. Unsupported characters are skipped.
func (k *Keyboard) Type(text string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, r := range text {
		s, ok := strokeFor(r)
		if !ok {
			continue
		}
		if err := k.write(s); err != nil {
			return err
		}
		time.Sleep(4 * time.Millisecond)
	}
	return nil
}

func (k *Keyboard) write(s keystroke) error {
	var b bytes.Buffer
	ev := func(typ, code uint16, val int32) {
		var e [inputEventSz]byte
		binary.LittleEndian.PutUint16(e[16:], typ)
		binary.LittleEndian.PutUint16(e[18:], code)
		binary.LittleEndian.PutUint32(e[20:], uint32(val))
		b.Write(e[:])
	}
	if s.shift {
		ev(evKey, KEY_LEFTSHIFT, 1)
	}
	ev(evKey, uint16(s.code), 1)
	ev(evSyn, 0, 0)
	ev(evKey, uint16(s.code), 0)
	if s.shift {
		ev(evKey, KEY_LEFTSHIFT, 0)
	}
	ev(evSyn, 0, 0)
	_, err := k.f.Write(b.Bytes())
	return err
}

func ioctl(fd uintptr, req, arg uintptr) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg); e != 0 {
		return e
	}
	return nil
}
