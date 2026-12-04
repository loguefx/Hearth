package api

// Home Assistant. The TV shows up there by itself as a media player (the DLNA renderer, with
// change events); for automations ("dim the lights when a film starts"), Hearth also calls a
// Home Assistant webhook whenever what the TV is doing changes.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"hearth/internal/config"
)

// Activity is what the TV is doing, as sent to the webhook.
type Activity struct {
	State   string `json:"state"`          // playing | paused | app | home | standby
	Kind    string `json:"kind,omitempty"` // video | live | music (playing / paused)
	Title   string `json:"title,omitempty"`
	App     string `json:"app,omitempty"`
	Profile string `json:"profile"`
	TV      string `json:"tv"`
}

func (s *Server) activity() Activity {
	a := Activity{State: "home", Profile: s.Profiles.Current().Name, TV: s.Settings.Get().TVName}
	switch {
	case s.Standby():
		a.State = "standby"
	default:
		if n, ok := s.Player.Now(); ok {
			a.State, a.Kind, a.Title = map[bool]string{true: "paused", false: "playing"}[n.Paused], "video", n.Title
			if n.Live {
				a.Kind = "live"
			}
			return a
		}
		if sp := s.spotifyNow(); sp.Active && sp.Title != "" {
			a.State, a.Kind, a.Title, a.App = map[bool]string{true: "playing", false: "paused"}[sp.Playing], "music", sp.Title+" · "+sp.Artists, "Spotify"
			return a
		}
		if fg := s.Launcher.Foreground(); fg != "" && fg != "shell" {
			a.State = "app"
			if app, found := s.Catalog.Get(fg); found {
				a.App = app.Name
			} else {
				a.App = fg
			}
		}
	}
	return a
}

func validWebhook(u string) bool {
	p, err := url.Parse(u)
	return err == nil && (p.Scheme == "http" || p.Scheme == "https") && p.Host != ""
}

func (s *Server) sendWebhook(ctx context.Context, hook string, a Activity) error {
	b, _ := json.Marshal(a)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", hook, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("Home Assistant said %s", resp.Status)
	}
	return nil
}

// RunHomeAssistant calls the webhook when the TV's activity changes (checked every 2 s;
// a pause shorter than that isn't sent).
func (s *Server) RunHomeAssistant(ctx context.Context) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	var last Activity
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		hook := s.Settings.Get().HomeAssistant.Webhook
		if hook == "" {
			last = Activity{}
			continue
		}
		a := s.activity()
		if a == last {
			continue
		}
		if err := s.sendWebhook(ctx, hook, a); err != nil {
			s.Log.Warn("Home Assistant webhook", "err", err)
			continue // try again next time
		}
		last = a
	}
}

// haSet saves the webhook (sending a test first) or clears it.
func (s *Server) haSet(w http.ResponseWriter, r *http.Request) {
	var req struct{ Webhook string }
	if !readJSON(w, r, &req) {
		return
	}
	hook := strings.TrimSpace(req.Webhook)
	if hook != "" {
		if !validWebhook(hook) {
			jsonErr(w, http.StatusBadRequest, "That isn't a web address (http://homeassistant.local:8123/api/webhook/…)")
			return
		}
		test := s.activity()
		test.State = "test"
		if err := s.sendWebhook(r.Context(), hook, test); err != nil {
			jsonErr(w, http.StatusBadGateway, "Home Assistant didn't take it: "+err.Error())
			return
		}
	}
	if _, err := s.Settings.Update(func(st *config.Settings) error { st.HomeAssistant.Webhook = hook; return nil }); err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w)
}
