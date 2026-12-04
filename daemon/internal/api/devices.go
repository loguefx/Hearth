package api

// Sound, display and Bluetooth: the TV box's own hardware settings.

import (
	"context"
	"net/http"
	"time"

	"hearth/internal/audio"
	"hearth/internal/bluetooth"
	"hearth/internal/config"
	"hearth/internal/display"
)

// In dev mode these would change the developer's own PC, so they're read-only there.
func (s *Server) devReadOnly(w http.ResponseWriter, what string) bool {
	if s.Dev {
		jsonErr(w, http.StatusConflict, what+" isn't changed from Hearth in dev mode")
		return true
	}
	return false
}

// --- sound ---

func (s *Server) sound(w http.ResponseWriter, r *http.Request) {
	st, err := audio.Get(r.Context())
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	st.Receiver, st.Codecs = audio.Receiver()
	if st.Codecs == nil {
		st.Codecs = []string{}
	}
	writeJSON(w, st)
}

func (s *Server) setSound(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Output string `json:"output"`
		Volume *int   `json:"volume"`
		Muted  *bool  `json:"muted"`
	}
	if !readJSON(w, r, &req) || s.devReadOnly(w, "Sound") {
		return
	}
	ctx := r.Context()
	var err error
	switch {
	case req.Output != "":
		err = audio.Select(ctx, req.Output)
	case req.Volume != nil:
		err = audio.SetVolume(ctx, *req.Volume)
	case req.Muted != nil:
		err = audio.SetMute(ctx, *req.Muted)
	}
	if err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.sound(w, r)
}

// --- display ---

type displayStatus struct {
	display.Status
	Auto bool `json:"auto"` // following the TV's preferred mode
}

func (s *Server) display(w http.ResponseWriter, r *http.Request) {
	st := displayStatus{Status: display.Status{Modes: []display.Mode{}}, Auto: s.Settings.Get().Display.Mode == ""}
	if s.Launcher.Mode == "sway" {
		var err error
		if st.Status, err = display.Get(r.Context()); err != nil {
			jsonErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	writeJSON(w, st)
}

// setDisplay switches mode. The UI asks "Keep this resolution?" and only then sends
// keep:true to save it, so a mode the TV can't show reverts after a few seconds.
func (s *Server) setDisplay(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mode string `json:"mode"` // "" = automatic
		Keep bool   `json:"keep"`
	}
	if !readJSON(w, r, &req) || s.devReadOnly(w, "The resolution") {
		return
	}
	if err := display.Set(r.Context(), req.Mode); err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Keep {
		if _, err := s.Settings.Update(func(st *config.Settings) error { st.Display.Mode = req.Mode; return nil }); err != nil {
			jsonErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	s.display(w, r)
}

// ApplyDisplay sets the saved (or automatic) mode once sway is up. Automatic also needs
// this: it picks the TV's preferred mode and the scale that keeps 4K looking like 1080p.
func (s *Server) ApplyDisplay() {
	if s.Launcher.Mode != "sway" || s.Dev {
		return
	}
	mode := s.Settings.Get().Display.Mode
	for i := 0; i < 30; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := display.Set(ctx, mode)
		cancel()
		if err == nil {
			return
		}
		if mode != "" && i == 5 {
			mode = "" // the saved mode is gone (different TV): fall back to automatic
		}
		time.Sleep(time.Second)
	}
}

// --- Bluetooth ---

func (s *Server) bluetoothStatus(w http.ResponseWriter, r *http.Request) {
	st, err := bluetooth.Get(r.Context())
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, st)
}

func (s *Server) bluetoothAction(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action  string `json:"action"` // scan | pair | connect | disconnect | forget | power
		Address string `json:"address"`
		On      bool   `json:"on"`
	}
	if !readJSON(w, r, &req) || s.devReadOnly(w, "Bluetooth") {
		return
	}
	ctx := r.Context()
	var err error
	switch req.Action {
	case "scan":
		bluetooth.Scan(20)
	case "pair":
		err = bluetooth.Pair(ctx, req.Address)
	case "connect":
		err = bluetooth.Connect(ctx, req.Address)
	case "disconnect":
		err = bluetooth.Disconnect(ctx, req.Address)
	case "forget":
		err = bluetooth.Forget(ctx, req.Address)
	case "power":
		err = bluetooth.SetPower(ctx, req.On)
	default:
		jsonErr(w, http.StatusBadRequest, "unknown action")
		return
	}
	if err != nil {
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.bluetoothStatus(w, r)
}
