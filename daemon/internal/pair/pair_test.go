package pair

import (
	"path/filepath"
	"testing"
)

func TestPairing(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "devices.json"))
	id, code := s.Start("Test phone")
	wrong := "0000"
	if code == wrong {
		wrong = "1111"
	}
	if _, err := s.Finish(id, wrong); err == nil {
		t.Fatal("wrong code accepted")
	}
	tok, err := s.Finish(id, code)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Check(tok); !ok {
		t.Fatal("token not accepted")
	}
	if _, err := s.Finish(id, code); err == nil {
		t.Fatal("pairing request reusable")
	}
	if _, ok := s.Check("nope"); ok {
		t.Fatal("bogus token accepted")
	}
}

func TestPairingLockout(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "devices.json"))
	id, code := s.Start("x")
	bad := "0000"
	if code == bad {
		bad = "1111"
	}
	for i := 0; i < 5; i++ {
		_, _ = s.Finish(id, bad)
	}
	if _, err := s.Finish(id, code); err == nil {
		t.Fatal("correct code accepted after 5 wrong attempts")
	}
}
