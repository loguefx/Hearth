package input

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"
)

func TestIRReceivers(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "rc0", "input7", "event7"), 0o755)
	os.WriteFile(filepath.Join(dir, "rc0", "input7", "name"), []byte("Media Center Ed. eHome Infrared Remote Transceiver (1784:0008)\n"), 0o644)
	os.MkdirAll(filepath.Join(dir, "rc1"), 0o755) // a receiver without an input device (CEC): skipped
	old := rcRoot
	rcRoot = dir
	defer func() { rcRoot = old }()
	r := IRReceivers()
	if len(r) != 1 || r[0].ID != "rc0" || r[0].Event != "/dev/input/event7" || r[0].Name == "" {
		t.Fatalf("%+v", r)
	}
}

func TestKeymapEntry(t *testing.T) {
	// The ioctl number encodes the struct's size: it must be 40 bytes.
	if s := unsafe.Sizeof(keymapEntry{}); s != 40 || (eviocSKeycodeV2>>16)&0x3fff != 40 {
		t.Fatal(s)
	}
	if k, ok := IRKey("ok"); !ok || k != KEY_ENTER {
		t.Fatal("ok key")
	}
}
