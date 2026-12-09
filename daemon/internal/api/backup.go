package api

// Backup and restore: one file (downloaded on the phone) with what makes a Hearth yours:
// settings, profiles and the parent PIN, Continue watching, learned remotes, channel lists
// and saved parties. Restoring it on a new or reset box brings all of that back.
//
// Not in it: sign-ins (Jellyfin tokens, the web apps' own sign-ins), paired phones, linked
// TVs, Wi-Fi passwords and Bluetooth pairings. Those belong to the device; after a restore
// you sign in to Jellyfin again and pair your phone again.
//
// Factory reset: erases all of that and starts first-time setup. On the device a root
// service (hearth-factory-reset.service) also forgets Wi-Fi networks and Bluetooth pairings
// and restarts; the installed system (and its update slots) stays as it is.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"hearth/internal/config"
)

const backupFormat = 1

type backupFile struct {
	Hearth  string                     `json:"hearth"` // "backup"
	Format  int                        `json:"format"`
	Version string                     `json:"version"`
	Made    time.Time                  `json:"made"`
	TVName  string                     `json:"tvName"`
	Files   map[string]json.RawMessage `json:"files"` // data-dir path → its JSON
}

// backupNames: which files of the data directory a backup carries. users/<id>/watch.json
// (each profile's Continue watching) are added by pattern.
var backupNames = []string{"settings.json", "profiles.json", "watch.json", "ir-keymap.json", "parties.json"}

var backupUserRe = regexp.MustCompile(`^users/[A-Za-z0-9_-]{1,40}/watch\.json$`)

func backupAllowed(name string) bool {
	for _, n := range backupNames {
		if n == name {
			return true
		}
	}
	return backupUserRe.MatchString(name)
}

// makeBackup reads the data directory into a backup, without sign-ins.
func (s *Server) makeBackup() (backupFile, error) {
	b := backupFile{Hearth: "backup", Format: backupFormat, Version: s.Version, Made: time.Now().UTC(),
		TVName: s.Settings.Get().TVName, Files: map[string]json.RawMessage{}}
	names := append([]string{}, backupNames...)
	if m, _ := filepath.Glob(filepath.Join(s.DataDir, "users", "*", "watch.json")); m != nil {
		for _, p := range m {
			rel, _ := filepath.Rel(s.DataDir, p)
			names = append(names, filepath.ToSlash(rel))
		}
	}
	for _, n := range names {
		var raw []byte
		switch n {
		case "settings.json":
			st := s.Settings.Get()
			st.Jellyfin.Token, st.Jellyfin.UserID = "", ""
			raw, _ = json.Marshal(st)
		case "profiles.json":
			data, err := os.ReadFile(filepath.Join(s.DataDir, n))
			if err != nil {
				continue
			}
			raw = stripProfileSignIns(data)
		default:
			data, err := os.ReadFile(filepath.Join(s.DataDir, filepath.FromSlash(n)))
			if err != nil || !json.Valid(data) {
				continue
			}
			raw = data
		}
		b.Files[n] = raw
	}
	return b, nil
}

// stripProfileSignIns removes each profile's Jellyfin token (keeps the server and user
// name, so signing in again is quick) and the daily watching-time counters.
func stripProfileSignIns(data []byte) []byte {
	var f map[string]any
	if json.Unmarshal(data, &f) != nil {
		return data
	}
	if ps, ok := f["profiles"].([]any); ok {
		for _, p := range ps {
			if pm, ok := p.(map[string]any); ok {
				if jf, ok := pm["jellyfin"].(map[string]any); ok {
					delete(jf, "token")
					delete(jf, "userId")
				}
			}
		}
	}
	delete(f, "used")
	delete(f, "extra")
	out, _ := json.Marshal(f)
	return out
}

func (s *Server) backupDownload(w http.ResponseWriter, r *http.Request) {
	b, err := s.makeBackup()
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	name := fmt.Sprintf("hearth-backup-%s-%s.json", strings.ReplaceAll(strings.ToLower(safeFileName(b.TVName)), " ", "-"), time.Now().Format("2006-01-02"))
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	enc := json.NewEncoder(w)
	enc.SetIndent("", " ")
	_ = enc.Encode(b)
	s.Log.Info("backup downloaded", "files", len(b.Files))
}

// restoreBackup checks a backup and writes it into the data directory. Settings that
// belong to this box and its TV (screen mode, picture fit, sound delay, CEC device, the
// Jellyfin device id) are kept from this box.
func (s *Server) restoreBackup(b backupFile) error {
	if b.Hearth != "backup" || b.Format < 1 || len(b.Files) == 0 {
		return errors.New("that isn't a Hearth backup")
	}
	if b.Format > backupFormat {
		return errors.New("that backup is from a newer Hearth: update this one first")
	}
	for n, raw := range b.Files {
		if !backupAllowed(n) {
			return fmt.Errorf("unexpected file in the backup: %s", n)
		}
		if !json.Valid(raw) {
			return fmt.Errorf("%s in the backup is damaged", n)
		}
	}
	if raw, ok := b.Files["settings.json"]; ok {
		cur := s.Settings.Get()
		next := config.Defaults()
		if err := json.Unmarshal(raw, &next); err != nil {
			return fmt.Errorf("the backup's settings are damaged: %v", err)
		}
		next.SetupDone = true
		next.Display.Mode, next.Overscan, next.SoundDelay, next.CEC.Device = cur.Display.Mode, cur.Overscan, cur.SoundDelay, cur.CEC.Device
		next.Jellyfin.DeviceID = cur.Jellyfin.DeviceID
		if next.TMDBKey == "" {
			next.TMDBKey = cur.TMDBKey
		}
		next.TMDBSet = next.TMDBKey != ""
		if _, err := s.Settings.Update(func(st *config.Settings) error { *st = next; return nil }); err != nil {
			return err
		}
	}
	for n, raw := range b.Files {
		if n == "settings.json" {
			continue
		}
		p := filepath.Join(s.DataDir, filepath.FromSlash(n))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		if err := writeFileAtomic(p, raw); err != nil {
			return err
		}
	}
	return nil
}

func writeFileAtomic(p string, data []byte) error {
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (s *Server) backupRestore(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var b backupFile
	if err := json.Unmarshal(data, &b); err != nil {
		jsonErr(w, http.StatusBadRequest, "that isn't a Hearth backup")
		return
	}
	s.Player.Stop()
	if err := s.restoreBackup(b); err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Log.Info("backup restored", "from", b.TVName, "made", b.Made, "files", len(b.Files))
	writeJSON(w, map[string]any{"ok": true, "tvName": b.TVName, "restarting": true})
	s.Bus.Publish("toast", map[string]string{"title": "Backup restored", "detail": "Hearth is restarting with your settings.", "icon": "✓"})
	s.restartSoon()
}

// restartSoon restarts hearthd (same PID) so everything reloads from the data directory.
func (s *Server) restartSoon() {
	if s.Restart == nil {
		return
	}
	go func() {
		time.Sleep(time.Second)
		s.Restart()
	}()
}

// --- factory reset ---------------------------------------------------------------

// resetUnit erases Wi-Fi, Bluetooth and Hearth's data as root and restarts the device.
const resetUnit = "hearth-factory-reset.service"

func (s *Server) factoryReset(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Confirm string `json:"confirm"` // must be "erase"
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.Confirm != "erase" {
		jsonErr(w, http.StatusBadRequest, "not confirmed")
		return
	}
	if s.Dev {
		jsonErr(w, http.StatusConflict, "factory reset is off in dev mode (it would erase your PC's Hearth data)")
		return
	}
	s.Log.Warn("factory reset requested")
	s.Player.Stop()
	ok(w)
	s.Bus.Publish("toast", map[string]string{"title": "Erasing Hearth", "detail": "It restarts into first-time setup in a minute.", "icon": "⟲"})
	go func() {
		time.Sleep(800 * time.Millisecond)
		// The service stops hearthd, erases, and reboots; --no-block so this call returns.
		if out, err := exec.Command("systemctl", "start", "--no-block", resetUnit).CombinedOutput(); err != nil {
			s.Log.Error("factory reset failed to start", "err", err, "out", string(out))
			s.Bus.Publish("toast", map[string]string{"title": "Couldn't reset", "detail": strings.TrimSpace(string(out)), "icon": "!"})
		}
	}()
}
