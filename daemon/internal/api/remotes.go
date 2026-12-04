package api

// Remotes: learning an infrared remote's buttons (see input/ir.go).

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"hearth/internal/input"
)

type irLearn struct {
	mu     sync.Mutex
	cancel context.CancelFunc
}

func (s *Server) irFile() string { return filepath.Join(s.DataDir, "ir-keymap.json") }

// IRMap is the learned map: scancode (hex) → action.
func (s *Server) irMap() map[uint32]string {
	b, err := os.ReadFile(s.irFile())
	if err != nil {
		return nil
	}
	var raw map[string]string
	_ = json.Unmarshal(b, &raw)
	out := map[uint32]string{}
	for k, v := range raw {
		if c, err := strconv.ParseUint(k, 0, 32); err == nil {
			out[uint32(c)] = v
		}
	}
	return out
}

// RunIR puts the learned buttons in each receiver's keymap, at start and when a receiver
// is plugged in.
func (s *Server) RunIR(ctx context.Context) {
	seen := ""
	for {
		ids := ""
		for _, r := range input.IRReceivers() {
			ids += r.ID + " "
		}
		if ids != seen {
			seen = ids
			if m := s.irMap(); len(m) > 0 && ids != "" {
				if err := input.ApplyIRMap(m); err != nil {
					s.Log.Warn("IR remote keymap", "err", err)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(15 * time.Second):
		}
	}
}

func (s *Server) irState(w http.ResponseWriter, r *http.Request) {
	recv := input.IRReceivers()
	if recv == nil {
		recv = []input.IRReceiver{}
	}
	if len(recv) == 0 && s.Dev { // try the learning screen with /api/ir/test-scan
		recv = append(recv, input.IRReceiver{ID: "dev", Name: "none (development mode: send codes to /api/ir/test-scan)"})
	}
	keys := []string{}
	for _, k := range input.IRKeys {
		keys = append(keys, k.Action)
	}
	writeJSON(w, map[string]any{"receivers": recv, "learned": len(s.irMap()), "keys": keys})
}

// irLearnStart grabs the receivers for 3 minutes and sends each button's code to the
// interface ("ir-scan" events) while the person presses them.
func (s *Server) irLearnStart(w http.ResponseWriter, r *http.Request) {
	recv := input.IRReceivers()
	if len(recv) == 0 && !s.Dev {
		jsonErr(w, http.StatusNotFound, "No infrared receiver is connected")
		return
	}
	s.irl.mu.Lock()
	if s.irl.cancel != nil {
		s.irl.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	s.irl.cancel = cancel
	s.irl.mu.Unlock()
	for _, rc := range recv {
		go func(rc input.IRReceiver) {
			err := input.ReadScancodes(ctx, rc.Event, func(code uint32) {
				s.Bus.Publish("ir-scan", fmt.Sprintf("0x%x", code))
			})
			if err != nil && ctx.Err() == nil {
				s.Log.Warn("IR receiver", "rc", rc.ID, "err", err)
			}
		}(rc)
	}
	ok(w)
}

func (s *Server) irLearnStop(w http.ResponseWriter, r *http.Request) {
	s.irl.mu.Lock()
	if s.irl.cancel != nil {
		s.irl.cancel()
		s.irl.cancel = nil
	}
	s.irl.mu.Unlock()
	ok(w)
}

// irSave stores the learned buttons (action → scancode) and applies them.
func (s *Server) irSave(w http.ResponseWriter, r *http.Request) {
	var req struct{ Keys map[string]string }
	if !readJSON(w, r, &req) {
		return
	}
	raw := map[string]string{}
	actions := []string{}
	for _, k := range input.IRKeys {
		actions = append(actions, k.Action)
	}
	for action, code := range req.Keys {
		c, err := strconv.ParseUint(code, 0, 32)
		if err != nil || !slices.Contains(actions, action) {
			jsonErr(w, http.StatusBadRequest, "bad button "+action)
			return
		}
		raw[fmt.Sprintf("0x%x", c)] = action
	}
	b, _ := json.MarshalIndent(raw, "", "  ")
	if err := os.WriteFile(s.irFile(), b, 0o644); err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.irLearnStop(httptestDiscard{}, r)
	if s.Dev {
		ok(w) // (no receiver to give it to)
		return
	}
	if err := input.ApplyIRMap(s.irMap()); err != nil {
		jsonErr(w, http.StatusInternalServerError, "Saved, but the receiver didn't take it: "+err.Error())
		return
	}
	ok(w)
}

// httptestDiscard is a ResponseWriter that drops what's written (to reuse a handler).
type httptestDiscard struct{}

func (httptestDiscard) Header() http.Header         { return http.Header{} }
func (httptestDiscard) Write(b []byte) (int, error) { return len(b), nil }
func (httptestDiscard) WriteHeader(int)             {}

// irTestScan (development mode only) stands in for a receiver: it sends a button code to the
// learning screen.
func (s *Server) irTestScan(w http.ResponseWriter, r *http.Request) {
	if !s.Dev {
		http.NotFound(w, r)
		return
	}
	var req struct{ Code string }
	if !readJSON(w, r, &req) {
		return
	}
	s.Bus.Publish("ir-scan", req.Code)
	ok(w)
}
