package cast

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
)

func item(typ, code, data string) string {
	s := fmt.Sprintf("<item><type>%s</type><code>%s</code><length>%d</length>", hex.EncodeToString([]byte(typ)), hex.EncodeToString([]byte(code)), len(data))
	if data != "" {
		b := base64.StdEncoding.EncodeToString([]byte(data))
		s += "\n<data encoding=\"base64\">\n" + b[:len(b)/2] + "\n" + b[len(b)/2:] + "</data>"
	}
	return s + "</item>"
}

func TestParseMeta(t *testing.T) {
	ev, ok := parseMeta(item("core", "minm", "Clair de Lune"))
	if !ok || ev.typ != "core" || ev.code != "minm" || ev.data != "Clair de Lune" {
		t.Fatalf("%+v %v", ev, ok)
	}
	ev, ok = parseMeta(item("ssnc", "pend", ""))
	if !ok || ev.code != "pend" || ev.data != "" {
		t.Fatalf("%+v %v", ev, ok)
	}
	if _, ok := parseMeta("<item>garbage</item>"); ok {
		t.Fatal("garbage parsed")
	}
}

func TestAirPlayConfigQuoting(t *testing.T) {
	c := (&AirPlay{}).config(`Sam's "Den" TV\`, "/run/x")
	if !strings.Contains(c, `name = "Sam's \"Den\" TV\\";`) {
		t.Fatal(c)
	}
}
