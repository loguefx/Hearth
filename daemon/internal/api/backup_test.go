package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hearth/internal/config"
	"hearth/internal/profiles"
)

func TestBackupRoundTrip(t *testing.T) {
	// The old box: a Jellyfin sign-in, two profiles, history, a learned remote.
	oldDir := t.TempDir()
	old, _ := testServer(t)
	old.DataDir = oldDir
	old.Settings, _ = config.Open(filepath.Join(oldDir, "settings.json"))
	_, _ = old.Settings.Update(func(s *config.Settings) error {
		s.TVName, s.Theme, s.SetupDone = "Den", "light", true
		s.Jellyfin = config.Jellyfin{Server: "http://jf:8096", UserName: "sam", UserID: "u1", Token: "SECRET-TOKEN", DeviceID: "old-dev"}
		s.Overscan = 3
		return nil
	})
	old.Profiles = profiles.Open(oldDir)
	kid, _ := old.Profiles.Add("Mia", "")
	_ = os.WriteFile(filepath.Join(oldDir, "watch.json"), []byte(`[{"id":"a"}]`), 0o600)
	_ = os.MkdirAll(filepath.Join(oldDir, "users", kid.ID), 0o700)
	_ = os.WriteFile(filepath.Join(oldDir, "users", kid.ID, "watch.json"), []byte(`[{"id":"b"}]`), 0o600)
	_ = os.WriteFile(filepath.Join(oldDir, "ir-keymap.json"), []byte(`{"x":1}`), 0o600)
	_ = os.WriteFile(filepath.Join(oldDir, "devices.json"), []byte(`{"phone":"key"}`), 0o600)

	b, err := old.makeBackup()
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(b)
	if strings.Contains(string(raw), "SECRET-TOKEN") || strings.Contains(string(raw), "phone") {
		t.Fatalf("backup carries a sign-in or pairing: %s", raw)
	}

	// The new box keeps its own screen fit and Jellyfin device id.
	newDir := t.TempDir()
	nb, _ := testServer(t)
	nb.DataDir = newDir
	nb.Settings, _ = config.Open(filepath.Join(newDir, "settings.json"))
	_, _ = nb.Settings.Update(func(s *config.Settings) error { s.Jellyfin.DeviceID, s.Overscan = "new-dev", 0; return nil })
	if err := nb.restoreBackup(b); err != nil {
		t.Fatal(err)
	}
	st := nb.Settings.Get()
	if st.TVName != "Den" || st.Theme != "light" || !st.SetupDone || st.Jellyfin.Server != "http://jf:8096" || st.Jellyfin.Token != "" {
		t.Errorf("settings not restored: %+v", st)
	}
	if st.Jellyfin.DeviceID != "new-dev" || st.Overscan != 0 {
		t.Errorf("box-specific settings overwritten: dev=%q overscan=%d", st.Jellyfin.DeviceID, st.Overscan)
	}
	if got, _ := os.ReadFile(filepath.Join(newDir, "users", kid.ID, "watch.json")); string(got) != `[{"id":"b"}]` {
		t.Errorf("profile history: %q", got)
	}
	if ps := profiles.Open(newDir).List(); len(ps) != 2 {
		t.Errorf("profiles: %+v", ps)
	}

	// Files outside the list are refused.
	b.Files["../../etc/passwd"] = json.RawMessage(`{}`)
	if err := nb.restoreBackup(b); err == nil {
		t.Error("path outside the backup list accepted")
	}
	delete(b.Files, "../../etc/passwd")
	b.Files["users/../../x/watch.json"] = json.RawMessage(`{}`)
	if err := nb.restoreBackup(b); err == nil {
		t.Error("traversal in a profile path accepted")
	}
}
