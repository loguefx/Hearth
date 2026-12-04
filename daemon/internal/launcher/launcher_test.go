package launcher

import (
	"log/slog"
	"slices"
	"testing"
	"time"

	"hearth/internal/catalog"
)

func TestAppHostsAndAlive(t *testing.T) {
	app := catalog.App{ID: "netflix", URL: "https://www.netflix.com/browse", Hosts: []string{"netflix.com", "www.netflix.com"}}
	hosts := appHosts(app, "https://www.netflix.com/watch/1")
	if !slices.Equal(hosts, []string{"netflix.com"}) {
		t.Fatalf("hosts %v", hosts)
	}
	l := &Launcher{log: slog.Default(), running: map[string]*proc{"netflix": {hosts: hosts}, "hulu": {hosts: []string{"hulu.com"}}}}
	l.Alive("assets.netflix.com")
	if l.running["netflix"].alive.IsZero() || !l.running["hulu"].alive.IsZero() {
		t.Fatal("heartbeat matched the wrong app")
	}
	l.Alive("evilnetflix.com")
	before := l.running["netflix"].alive
	time.Sleep(time.Millisecond)
	l.Alive("notnetflix.com")
	if l.running["netflix"].alive != before {
		t.Fatal("a look-alike host counted as netflix")
	}
}
