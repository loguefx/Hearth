package api

// What's new after an update: shown once on the TV (Hearth's own updates with their
// release notes, a rolled-back update, and system updates installed overnight).

import (
	"net/http"
	"os"
	"strings"
	"time"

	"hearth/internal/update"
)

var systemUpdatedFile = "/data/system/updated"

func (s *Server) news(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{}
	if n, ok := update.ReadNews(s.DataDir); ok && (n.Version == s.Version || n.RolledBack) {
		out["app"] = n
	}
	// System (A/B) updates: newer than the last one the TV showed.
	if b, err := os.ReadFile(systemUpdatedFile); err == nil {
		at := strings.TrimSpace(string(b))
		seen, _ := os.ReadFile(s.DataDir + "/system-news-seen")
		if t, err := time.Parse(time.RFC3339, at); err == nil && at != strings.TrimSpace(string(seen)) && time.Since(t) < 7*24*time.Hour {
			out["system"] = at
		}
	}
	writeJSON(w, out)
}

func (s *Server) newsSeen(w http.ResponseWriter, r *http.Request) {
	update.NewsSeen(s.DataDir)
	if b, err := os.ReadFile(systemUpdatedFile); err == nil {
		_ = os.WriteFile(s.DataDir+"/system-news-seen", b, 0o644)
	}
	ok(w)
}
