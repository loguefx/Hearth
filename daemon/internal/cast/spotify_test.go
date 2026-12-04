package cast

import (
	"slices"
	"testing"
)

func TestSpotifyArgs(t *testing.T) {
	a := (&Spotify{Cache: "/var/lib/hearth/spotify"}).args("Living Room", "/run/hook")
	for _, want := range [][2]string{{"--name", "Living Room"}, {"--device-type", "tv"}, {"--backend", "pulseaudio"}, {"--onevent", "/run/hook"}, {"--system-cache", "/var/lib/hearth/spotify"}} {
		i := slices.Index(a, want[0])
		if i < 0 || a[i+1] != want[1] {
			t.Fatalf("%v missing %v", a, want)
		}
	}
}
