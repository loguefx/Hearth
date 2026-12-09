package api

// Diagnostics: one download (from the phone remote) with what's needed to work out a
// problem on someone else's TV: the system, settings without sign-ins or keys, the state of
// the display, sound, network and Bluetooth, and the system logs with tokens scrubbed.

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"hearth/internal/audio"
	"hearth/internal/display"
	"hearth/internal/sysinfo"
)

// secrets in logs and command output: tokens, keys, passwords, webhook ids.
var secretRe = regexp.MustCompile(`(?i)((?:api_key|apikey|access_token|token|key|password|pw|psk|secret|auth|deviceauth)["']?\s*[=:]\s*["']?)[^\s"'&,}]{6,}|(/api/webhook/)[^\s"'/]+|(X-Hearth-Key:\s*)\S+`)

func scrub(s string) string {
	return secretRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := secretRe.FindStringSubmatch(m)
		for _, prefix := range sub[1:] {
			if prefix != "" {
				return prefix + "•••"
			}
		}
		return "•••"
	})
}

func run(ctx context.Context, name string, args ...string) string {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil && len(out) == 0 {
		return fmt.Sprintf("(%s: %v)", name, err)
	}
	return string(out)
}

// diagnosticsFiles gathers the bundle's files (name → contents), all scrubbed.
func (s *Server) diagnosticsFiles(ctx context.Context) map[string]string {
	st := s.Settings.Get()
	// Settings without sign-ins, keys or the webhook.
	st.Jellyfin.Token, st.TMDBKey, st.HomeAssistant.Webhook = "", "", map[bool]string{true: "(set)", false: ""}[st.HomeAssistant.Webhook != ""]
	info := map[string]any{
		"version": s.Version, "dev": s.Dev, "mode": s.Launcher.Mode, "made": time.Now().Format(time.RFC3339),
		"system": sysinfo.Get(), "settings": st, "running": s.Launcher.Running(), "foreground": s.Launcher.Foreground(),
		"standby": s.Standby(), "profiles": len(s.Profiles.List()), "catalogErrors": s.Catalog.Errors(),
		"jellyfinConnected": s.Jellyfin.Connected(),
	}
	if n, ok := s.Player.Now(); ok {
		info["playing"] = n
	}
	if d, err := display.Get(ctx); err == nil {
		info["display"] = d
	}
	if a, err := audio.Get(ctx); err == nil {
		a.Receiver, a.Codecs = audio.Receiver()
		info["sound"] = a
	}
	if s.CEC != nil {
		info["cec"] = s.CEC.Status()
	}
	b, _ := json.MarshalIndent(info, "", "  ")
	files := map[string]string{"hearth.json": string(b)}
	if hw, err := json.MarshalIndent(s.hwItems(ctx), "", "  "); err == nil {
		files["hardware-check.json"] = string(hw)
	}
	cmds := map[string][]string{
		"journal.txt":          {"journalctl", "-b", "--no-pager", "-o", "short-iso", "-n", "8000"},
		"journal-previous.txt": {"journalctl", "-b", "-1", "--no-pager", "-o", "short-iso", "-p", "warning", "-n", "2000"},
		"kernel.txt":           {"journalctl", "-b", "-k", "--no-pager", "-o", "short-iso", "-n", "3000"},
		"failed-services.txt":  {"systemctl", "--failed", "--no-pager", "--all"},
		"network.txt":          {"ip", "addr"},
		"wifi.txt":             {"nmcli", "-f", "GENERAL.STATE,GENERAL.CONNECTION,WIFI-PROPERTIES,IP4", "device", "show"},
		"sound.txt":            {"wpctl", "status"},
		"outputs.txt":          {"swaymsg", "-t", "get_outputs"},
		"bluetooth.txt":        {"bluetoothctl", "devices"},
		"disk.txt":             {"df", "-h"},
		"memory.txt":           {"free", "-m"},
		"slots.txt":            {"/usr/lib/hearth/slot", "status"},
		"usb.txt":              {"lsusb"},
	}
	for name, c := range cmds {
		if _, err := exec.LookPath(c[0]); err == nil {
			files[name] = scrub(run(ctx, c[0], c[1:]...))
		}
	}
	files["hearth.json"] = scrub(files["hearth.json"])
	return files
}

func (s *Server) diagnostics(w http.ResponseWriter, r *http.Request) {
	files := s.diagnosticsFiles(r.Context())
	name := fmt.Sprintf("hearth-diagnostics-%s-%s", strings.ReplaceAll(strings.ToLower(safeFileName(s.Settings.Get().TVName)), " ", "-"), time.Now().Format("2006-01-02-1504"))
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.tar.gz"`)
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	now := time.Now().Truncate(time.Second).Add(-time.Second)
	for f, body := range files {
		_ = tw.WriteHeader(&tar.Header{Name: name + "/" + f, Mode: 0o644, Size: int64(len(body)), ModTime: now})
		_, _ = tw.Write([]byte(body))
	}
	_ = tw.Close()
	_ = gz.Close()
	s.Log.Info("diagnostics downloaded", "files", len(files))
}

func safeFileName(s string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return -1
	}, s)
}
