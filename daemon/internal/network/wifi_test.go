package network

import (
	"reflect"
	"testing"
)

func TestSplitTerse(t *testing.T) {
	got := splitTerse(`*:My\:Net\\5G:78:WPA2`)
	want := []string{"*", `My:Net\5G`, "78", "WPA2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestWifiQR(t *testing.T) {
	if got := WifiQR(`Hearth;Setup`, "12345678"); got != `WIFI:T:WPA;S:Hearth\;Setup;P:12345678;;` {
		t.Fatal(got)
	}
}
