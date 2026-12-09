package api

// Accessibility: spoken feedback (the TV interface sends what's focused) and subtitle
// options for Hearth's player.

import (
	"fmt"
	"net/http"

	"hearth/internal/config"
)

func (s *Server) speak(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if s.Speech == nil || !s.Settings.Get().Accessibility.Speak {
		ok(w)
		return
	}
	if err := s.Speech.Say(req.Text); err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w)
}

// SubtitleArgs: mpv options for the subtitle size and style chosen in Accessibility.
func SubtitleArgs(a config.Accessibility) []string {
	var args []string
	if a.SubSize > 0 && a.SubSize != 100 {
		args = append(args, fmt.Sprintf("--sub-scale=%.2f", float64(max(50, min(a.SubSize, 300)))/100))
	}
	switch a.SubStyle {
	case "box":
		args = append(args, "--sub-border-style=background-box", "--sub-back-color=#C0000000", "--sub-shadow-offset=0")
	case "yellow":
		args = append(args, "--sub-color=#FFFF33", "--sub-border-color=#000000", "--sub-border-size=3.5")
	}
	if a.SubAlways {
		// Pick a subtitle track even when the audio is in your language.
		args = append(args, "--sid=auto", "--subs-fallback=yes", "--subs-with-matching-audio=yes")
	}
	return args
}
