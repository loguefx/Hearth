// Package speech reads text aloud for spoken feedback (Settings → Accessibility): the item
// in focus, messages on screen. It uses espeak-ng (in the device image), or
// speech-dispatcher's spd-say when that's what a PC has. A new phrase cuts off the last.
package speech

import (
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

type Speaker struct {
	mu   sync.Mutex
	cmd  *exec.Cmd
	Lang func() string // e.g. "en-US"
	Rate func() int    // words a minute
}

// Available reports whether there's a voice on this system.
func Available() bool { return engine() != "" }

func engine() string {
	for _, e := range []string{"espeak-ng", "spd-say"} {
		if _, err := exec.LookPath(e); err == nil {
			return e
		}
	}
	return ""
}

// Clean trims what's read to one short phrase without symbols that read badly.
func Clean(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	text = strings.NewReplacer("›", "", "✓", "selected,", "·", ",", "★", "", "☆", "", "▶", "", "⟳", "", "•", "").Replace(text)
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > 300 {
		r := []rune(text)
		text = string(r[:300])
	}
	return text
}

// Say stops what's being said and says text.
func (s *Speaker) Say(text string) error {
	text = Clean(text)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
		s.cmd = nil
	}
	if text == "" {
		return nil
	}
	rate := 170
	if s.Rate != nil && s.Rate() > 0 {
		rate = s.Rate()
	}
	lang := "en-us"
	if s.Lang != nil && s.Lang() != "" {
		lang = strings.ToLower(s.Lang())
	}
	var cmd *exec.Cmd
	switch engine() {
	case "espeak-ng":
		cmd = exec.Command("espeak-ng", "-v", lang, "-s", strconv.Itoa(rate), "--", text)
	case "spd-say":
		// spd-say's rate is -100…100 around its normal speed (~170).
		cmd = exec.Command("spd-say", "-C")
		_ = cmd.Run()
		cmd = exec.Command("spd-say", "-l", strings.SplitN(lang, "-", 2)[0], "-r", strconv.Itoa(max(-100, min(100, (rate-170)/2))), "--", text)
	default:
		return nil
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	s.cmd = cmd
	go func() { _ = cmd.Wait() }()
	return nil
}
