package api

// Hardware check (Settings → About → Hardware check): a walk through everything that can
// only be tested on a real TV. Hearth fills in what it can tell by itself; the person
// answers what needs eyes and ears ("Did you hear it?"). Answers are kept and go into the
// diagnostics download, so whoever helps sees exactly what works on this TV.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"hearth/internal/audio"
	"hearth/internal/bluetooth"
	"hearth/internal/display"
	"hearth/internal/network"
	"hearth/internal/sysinfo"
)

type hwItem struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Auto   string `json:"auto"`   // ok | warn | fail | "" (Hearth can't tell)
	Found  string `json:"found"`  // what Hearth found
	Ask    string `json:"ask"`    // the question for the person ("" = nothing to check by eye)
	Try    string `json:"try"`    // an action the screen offers: sound | remote | cec-wake | play | fit | drm
	Answer string `json:"answer"` // yes | no | "" (not answered)
	Note   string `json:"note"`   // what to do if it's wrong
}

var hwMu sync.Mutex

func (s *Server) hwPath() string { return filepath.Join(s.DataDir, "hwcheck.json") }

func (s *Server) hwAnswers() map[string]string {
	hwMu.Lock()
	defer hwMu.Unlock()
	m := map[string]string{}
	if b, err := os.ReadFile(s.hwPath()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func (s *Server) hwItems(ctx context.Context) []hwItem {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	sys := sysinfo.Get()
	var items []hwItem

	// Picture.
	pic := hwItem{ID: "picture", Title: "Picture", Ask: "Is the picture sharp, with nothing cut off at the edges?", Try: "fit",
		Note: "Cut off: Settings → Display → Fit to screen. Blurry: pick the TV's own resolution in Settings → Display."}
	if d, err := display.Get(ctx); err == nil && d.Available {
		pic.Auto, pic.Found = "ok", strings.TrimSpace(d.Screen+" · "+d.Current)
	} else {
		pic.Found = "Hearth can't read the screen mode here."
	}
	items = append(items, pic)

	// Sound through the TV / receiver.
	snd := hwItem{ID: "sound", Title: "Sound", Ask: "Did you hear the test sound from the TV or speakers?", Try: "sound",
		Note: "Settings → Sound: pick the HDMI output, and check the TV isn't muted."}
	if a, err := audio.Get(ctx); err == nil && a.Available {
		for _, o := range a.Outputs {
			if o.Current {
				snd.Found = o.Name
			}
		}
		snd.Auto = "ok"
		if snd.Found == "" {
			snd.Auto, snd.Found = "warn", "No sound output selected"
		}
	} else {
		snd.Auto, snd.Found = "fail", "No sound system found"
	}
	items = append(items, snd)

	// Surround (HDMI audio formats the TV / receiver decodes).
	sur := hwItem{ID: "surround", Title: "Surround sound", Note: "Only matters with a soundbar or receiver. If films have no sound, turn off Settings → Sound → Surround passthrough."}
	recv, codecs := audio.Receiver()
	switch {
	case len(codecs) > 0:
		sur.Auto, sur.Found = "ok", fmt.Sprintf("%s decodes %s", nonEmpty(recv, "Your TV"), strings.ToUpper(strings.Join(codecs, ", ")))
		sur.Ask = "Play a film with 5.1 sound: does it come out of all your speakers?"
	case recv != "":
		sur.Auto, sur.Found = "ok", recv+" takes stereo only; Hearth mixes surround down"
	default:
		sur.Found = "The TV didn't say which sound formats it takes"
	}
	items = append(items, sur)

	// Video decoding.
	dec := hwItem{ID: "video", Title: "Video playback", Ask: "Play something from Jellyfin or a file for a minute: is it smooth, without stutters?", Try: "play",
		Note: "Stutters: try a lower quality in Jellyfin, or check the hardware tier in About."}
	if len(sys.HWDecode) > 0 {
		dec.Auto, dec.Found = "ok", "Hardware decoding: "+strings.Join(sys.HWDecode, ", ")
	} else {
		dec.Auto, dec.Found = "warn", "No hardware video decoding found: 4K and HEVC may stutter"
	}
	items = append(items, dec)

	// HDR / frame rate.
	items = append(items, hwItem{ID: "hdr", Title: "HDR and frame rate", Ask: "Play an HDR or 24p film: does the TV show HDR (or switch to 24 Hz) and look right?",
		Note: "If colours look washed out or the TV keeps blinking, turn off Settings → Display → HDR or Match frame rate."})

	// HDMI-CEC.
	c := hwItem{ID: "cec", Title: "TV remote (HDMI-CEC)", Ask: "Do the TV remote's arrows and OK move around Hearth?", Try: "remote",
		Note: "Turn on HDMI-CEC in the TV's settings (Anynet+, Simplink, Bravia Sync, …). Many PCs have no CEC: a Pulse-Eight USB adapter adds it."}
	if s.CEC != nil {
		st := s.CEC.Status()
		switch {
		case st.Available && st.TVName != "":
			c.Auto, c.Found = "ok", "Connected to "+st.TVName
		case st.Available:
			c.Auto, c.Found = "warn", "CEC adapter found; the TV hasn't answered"
		default:
			c.Auto, c.Found = "fail", nonEmpty(st.Message, "No HDMI-CEC on this device")
		}
	}
	items = append(items, c)
	items = append(items, hwItem{ID: "cec-power", Title: "TV on and off", Ask: "Turn the TV off and on: does Hearth sleep and wake with it? (Press Wake TV to test switching it on.)", Try: "cec-wake",
		Note: "Settings → HDMI-CEC: Turn on the TV, and Settings → System: Sleep with the TV."})

	// Network.
	nw := hwItem{ID: "network", Title: "Network"}
	if st := network.GetStatus(ctx); st.Ethernet {
		nw.Auto, nw.Found = "ok", "Wired"
	} else if st.Connected != "" {
		nw.Auto, nw.Found = "ok", "Wi-Fi: "+st.Connected
	} else if st.Available {
		nw.Auto, nw.Found = "fail", "Not connected"
	} else {
		nw.Found = nonEmpty(st.Message, "Managed by your PC")
	}
	items = append(items, nw)

	// Bluetooth.
	bt := hwItem{ID: "bluetooth", Title: "Bluetooth", Note: "Headphones and game controllers need it. A USB Bluetooth adapter adds it."}
	if st, err := bluetooth.Get(ctx); err == nil && st.Available {
		bt.Auto, bt.Found = "ok", fmt.Sprintf("Adapter found · %d paired", len(st.Devices))
	} else {
		bt.Auto, bt.Found = "warn", "No Bluetooth adapter"
	}
	items = append(items, bt)

	// Protected video (Widevine) for Netflix and the rest.
	drm := hwItem{ID: "drm", Title: "Streaming apps (protected video)", Ask: "Open Netflix, Disney+ or another app you use and play something: does it play?", Try: "drm",
		Note: "If it says the browser isn't supported, Widevine is missing: download diagnostics and send them."}
	wv := os.Getenv("HEARTH_WIDEVINE_DIR")
	if wv == "" {
		wv = "/opt/WidevineCdm"
	}
	if _, err := os.Stat(wv); err == nil {
		drm.Auto, drm.Found = "ok", "Widevine installed"
	} else if s.Dev {
		drm.Found = "Your PC's browser handles it"
	} else {
		drm.Auto, drm.Found = "warn", "Widevine not installed yet (it downloads on its own)"
	}
	items = append(items, drm)

	// Phone remote.
	ph := hwItem{ID: "phone", Title: "Phone remote", Ask: "Does the phone remote control the TV, and type into search?",
		Note: "Phone and TV must be on the same network. Pair it again in Settings → Remotes."}
	if n := len(s.Pairs.List()); n > 0 {
		ph.Auto, ph.Found = "ok", plural(n, "phone")+" paired"
	} else {
		ph.Auto, ph.Found = "warn", "No phone paired yet"
	}
	items = append(items, ph)

	ans := s.hwAnswers()
	for i := range items {
		items[i].Answer = ans[items[i].ID]
	}
	return items
}

func nonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func (s *Server) hwCheck(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"items": s.hwItems(r.Context())})
}

func (s *Server) hwAnswer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID, Answer string
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.Answer != "yes" && req.Answer != "no" && req.Answer != "" || len(req.ID) > 32 {
		jsonErr(w, http.StatusBadRequest, "answer yes or no")
		return
	}
	m := s.hwAnswers()
	hwMu.Lock()
	defer hwMu.Unlock()
	if req.Answer == "" {
		delete(m, req.ID)
	} else {
		m[req.ID] = req.Answer
	}
	m["_at"] = time.Now().UTC().Format(time.RFC3339)
	b, _ := json.Marshal(m)
	if err := writeFileAtomic(s.hwPath(), b); err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w)
}
