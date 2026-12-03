package clock

import (
	"slices"
	"strings"
	"testing"
)

func TestZoneFromLink(t *testing.T) {
	for in, want := range map[string]string{
		"/usr/share/zoneinfo/America/Los_Angeles":        "America/Los_Angeles",
		"../usr/share/zoneinfo/Europe/Berlin":            "Europe/Berlin",
		"/usr/share/zoneinfo/posix/America/Indiana/Knox": "America/Indiana/Knox",
		"/usr/share/zoneinfo/Etc/UTC":                    "Etc/UTC",
		"/somewhere/else":                                "UTC",
	} {
		if got := zoneFromLink(in); got != want {
			t.Errorf("zoneFromLink(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseZoneTab(t *testing.T) {
	tab := "# comment\n" +
		"US\t+340308-1181434\tAmerica/Los_Angeles\tPacific\n" +
		"DE,DK\t+5230+01322\tEurope/Berlin\n" +
		"US\t+404251-0740023\tAmerica/New_York\tEastern (most areas)\n"
	got := parseZoneTab(strings.NewReader(tab))
	want := []string{"UTC", "America/Los_Angeles", "America/New_York", "Europe/Berlin"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
