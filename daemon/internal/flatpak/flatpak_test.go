package flatpak

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A stand-in flatpak that records its arguments; "info" fails until "install" ran.
func fake(t *testing.T) string {
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho \"$*\" >> " + log + "\n" +
		"case \"$1\" in info) [ -e " + dir + "/done ] || { echo 'error: tv.plex.PlexHTPC not installed' >&2; exit 1; } ;;\n" +
		"install) touch " + dir + "/done ;; esac\n"
	if err := os.WriteFile(filepath.Join(dir, "flatpak"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return log
}

func TestInstallFlow(t *testing.T) {
	log := fake(t)
	ctx := context.Background()
	if !Available() {
		t.Fatal("fake flatpak not found")
	}
	if Installed(ctx, "tv.plex.PlexHTPC") {
		t.Fatal("installed before install")
	}
	if err := Install(ctx, "tv.plex.PlexHTPC"); err != nil {
		t.Fatal(err)
	}
	if !Installed(ctx, "tv.plex.PlexHTPC") {
		t.Fatal("not installed after install")
	}
	if err := Uninstall(ctx, "tv.plex.PlexHTPC"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(log)
	calls := strings.Split(strings.TrimSpace(string(b)), "\n")
	want := []string{
		"info --user tv.plex.PlexHTPC",
		"remote-add --user --if-not-exists flathub " + flathub,
		"install --user --noninteractive -y flathub tv.plex.PlexHTPC",
		"info --user tv.plex.PlexHTPC",
		"uninstall --user --noninteractive -y tv.plex.PlexHTPC",
		"uninstall --user --noninteractive -y --unused",
	}
	if strings.Join(calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls:\n%s", strings.Join(calls, "\n"))
	}
}

func TestErrorMessage(t *testing.T) {
	fake(t)
	_, err := run(context.Background(), "info", "--user", "x")
	if err == nil || err.Error() != "tv.plex.PlexHTPC not installed" {
		t.Fatalf("err = %v", err)
	}
}
