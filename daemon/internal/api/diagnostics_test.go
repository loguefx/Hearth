package api

import (
	"strings"
	"testing"
)

func TestScrub(t *testing.T) {
	in := `GET /Videos/x/stream?static=true&api_key=0123456789abcdef&MediaSourceId=1
Authorization: MediaBrowser Client="Hearth", Token="a1b2c3d4e5f6"
{"tmdbKey":"secretsecret1","password":"hunter22"}
psk=MyWifiPassword
http://homeassistant.local:8123/api/webhook/hearth-living-room-abc123
X-Hearth-Key: 9f8e7d6c5b4a
DeviceAuth=AbCdEfGhIjKlMn
mpv playing title="Midnight City" position=42`
	out := scrub(in)
	for _, secret := range []string{"0123456789abcdef", "a1b2c3d4e5f6", "secretsecret1", "hunter22", "MyWifiPassword", "hearth-living-room-abc123", "9f8e7d6c5b4a", "AbCdEfGhIjKlMn"} {
		if strings.Contains(out, secret) {
			t.Errorf("%q left in:\n%s", secret, out)
		}
	}
	for _, keep := range []string{"MediaSourceId=1", "Midnight City", "/api/webhook/•••", "position=42"} {
		if !strings.Contains(out, keep) {
			t.Errorf("%q lost:\n%s", keep, out)
		}
	}
}
