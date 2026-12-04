package api

// Spotify Connect: what librespot reports (through `hearthd -event spotify`), for the TV's
// Now playing screen and the phone remote.

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type spotifyState struct {
	mu       sync.Mutex
	active   bool
	playing  bool
	title    string
	artists  string
	album    string
	cover    string
	client   string
	duration float64 // seconds
	position float64 // seconds, at `at`
	at       time.Time
}

// SpotifyNow is what the interface shows.
type SpotifyNow struct {
	Active   bool    `json:"active"`
	Playing  bool    `json:"playing"`
	Title    string  `json:"title"`
	Artists  string  `json:"artists"`
	Album    string  `json:"album"`
	Cover    string  `json:"cover,omitempty"`
	Client   string  `json:"client,omitempty"` // the phone or computer playing
	Duration float64 `json:"duration"`
	Position float64 `json:"position"`
}

func (s *Server) spotifyNow() SpotifyNow {
	s.sp.mu.Lock()
	defer s.sp.mu.Unlock()
	pos := s.sp.position
	if s.sp.playing {
		pos += time.Since(s.sp.at).Seconds()
	}
	if s.sp.duration > 0 {
		pos = min(pos, s.sp.duration)
	}
	return SpotifyNow{s.sp.active, s.sp.playing, s.sp.title, s.sp.artists, s.sp.album, s.sp.cover, s.sp.client, s.sp.duration, pos}
}

// MusicPlaying: Spotify is playing on the TV (counts as "someone is using it").
func (s *Server) MusicPlaying() bool {
	s.sp.mu.Lock()
	defer s.sp.mu.Unlock()
	return s.sp.playing
}

func (s *Server) spotifyGet(w http.ResponseWriter, r *http.Request) { writeJSON(w, s.spotifyNow()) }

func (s *Server) spotifyEvent(w http.ResponseWriter, r *http.Request) {
	var ev map[string]string
	if !readJSON(w, r, &ev) {
		return
	}
	ms := func(k string) float64 {
		v, _ := strconv.ParseFloat(ev[k], 64)
		return v / 1000
	}
	first := func(v string) string { return strings.TrimSpace(strings.SplitN(v, "\n", 2)[0]) }
	startedPlaying := false
	s.sp.mu.Lock()
	switch ev["player_event"] {
	case "track_changed":
		s.sp.title, s.sp.album = ev["name"], ev["album"]
		s.sp.artists = strings.Join(strings.FieldsFunc(ev["artists"], func(r rune) bool { return r == '\n' }), ", ")
		s.sp.cover = first(ev["covers"])
		if d := ms("duration_ms"); d > 0 {
			s.sp.duration = d
		}
		s.sp.position, s.sp.at, s.sp.active = 0, time.Now(), true
	case "playing":
		startedPlaying = !s.sp.playing
		s.sp.playing, s.sp.active = true, true
		s.sp.position, s.sp.at = ms("position_ms"), time.Now()
	case "paused":
		s.sp.playing = false
		s.sp.position, s.sp.at = ms("position_ms"), time.Now()
	case "seeked", "position_correction":
		s.sp.position, s.sp.at = ms("position_ms"), time.Now()
	case "session_client_changed":
		s.sp.client = ev["client_name"]
	case "session_connected":
		s.sp.active = true
	case "stopped", "session_disconnected", "unavailable":
		s.sp.playing, s.sp.active = false, false
	}
	s.sp.mu.Unlock()
	if startedPlaying {
		_ = s.Player.Pause() // the TV's own video makes way for the music
		s.wakeTV()
		s.Active()
	}
	s.Bus.Publish("spotify", s.spotifyNow())
	ok(w)
}
