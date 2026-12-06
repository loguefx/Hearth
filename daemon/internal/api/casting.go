package api

// Casting from phone apps into the native player.

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"path"
	"slices"
	"time"

	"hearth/internal/cast"
	"hearth/internal/player"
	"strconv"
	"strings"

	"hearth/internal/audio"
	"hearth/internal/jellyfin"
)

// notice shows a short message on the TV (a toast in the interface).
func (s *Server) notice(title, detail string) {
	s.Bus.Publish("notice", map[string]string{"title": title, "detail": detail})
}

// RunJellyfinRemote makes this TV a "Play on" target in Jellyfin's apps while Jellyfin is
// connected and the setting is on.
func (s *Server) RunJellyfinRemote(ctx context.Context) {
	r := &jellyfin.Remote{
		C: s.Jellyfin, Log: s.Log,
		Enabled: func() bool { return s.Settings.Get().Casting.Jellyfin },
		Do: jellyfin.Commands{
			Play: func(ids []string, start float64, has bool) {
				s.notice("Playing from Jellyfin", "Sent from a phone")
				if err := s.playJellyfinAt(ids[0], start, has); err != nil {
					s.notice("Couldn't play that", err.Error())
				}
			},
			Playstate:   func(cmd string, seek float64) { s.playerCommand(strings.ToLower(cmd), seek) },
			SyncGroup:   s.togetherGroup,
			SyncCommand: s.togetherCommand,
			General: func(name string, args map[string]string) {
				ctx := context.Background()
				if s.Dev && name != "DisplayMessage" {
					return // volume would change the developer's own PC (like /api/sound in dev mode)
				}
				switch name {
				case "SetVolume":
					v, _ := strconv.Atoi(args["Volume"])
					_ = audio.SetVolume(ctx, v)
				case "VolumeUp", "VolumeDown":
					st, _ := audio.Get(ctx)
					d := 5
					if name == "VolumeDown" {
						d = -5
					}
					_ = audio.SetVolume(ctx, st.Volume+d)
				case "Mute", "Unmute":
					_ = audio.SetMute(ctx, name == "Mute")
				case "ToggleMute":
					st, _ := audio.Get(ctx)
					_ = audio.SetMute(ctx, !st.Muted)
				case "DisplayMessage":
					s.notice(args["Header"], args["Text"])
				}
			},
		},
	}
	r.Run(ctx)
}

// playerCommand controls whatever the native player is playing.
func (s *Server) playerCommand(cmd string, seconds float64) {
	if !s.Player.Playing() {
		return
	}
	ask := s.togetherAsk // watching together: ask the group
	if s.inParty() {
		ask = s.partyAsk
	}
	if s.inGroup() || s.inParty() {
		n, _ := s.Player.Now()
		switch cmd {
		case "pause":
			ask([]string{"pause"})
			return
		case "unpause", "play":
			ask([]string{"unpause"})
			return
		case "playpause":
			if s.inParty() { // this TV may be paused just to stay in step: go by the party
				_ = s.partyControl("toggle", 0)
				return
			}
			if n.Paused {
				ask([]string{"unpause"})
			} else {
				ask([]string{"pause"})
			}
			return
		case "stop":
			if s.inParty() {
				s.leaveParty()
				return
			}
		case "seek":
			ask([]string{"seek", strconv.FormatFloat(seconds, 'f', 2, 64)})
			return
		}
	}
	switch cmd {
	case "pause":
		_ = s.Player.Command("set_property", "pause", true)
	case "unpause", "play":
		_ = s.Player.Command("set_property", "pause", false)
	case "playpause":
		_ = s.Player.Command("cycle", "pause")
	case "stop":
		s.Player.Stop()
	case "seek":
		_ = s.Player.Command("seek", seconds, "absolute")
	case "nexttrack":
		_ = s.Player.Command("playlist-next")
	case "previoustrack":
		_ = s.Player.Command("seek", 0, "absolute")
	}
}

// GamepadAction handles a game controller press. In YouTube's TV interface (and other
// "leanback" apps) the page reads controllers itself, so only Home and Menu go through.
func (s *Server) GamepadAction(a string) {
	app, ok := s.Catalog.Get(s.Launcher.Foreground())
	// Game streaming (Steam Link, Moonlight) gets the controller to itself, Guide button too:
	// the TV remote or the phone takes you back Home.
	if ok && app.Category == "games" && app.Kind == "native" {
		return
	}
	if a != "home" && a != "menu" && ok && app.Kind == "leanback" {
		return
	}
	s.Action(a)
}

// --- DLNA / YouTube receivers -------------------------------------------------------

// castHost is Hearth as seen by the cast receivers.
type castHost struct{ s *Server }

func (s *Server) CastHost() cast.Host { return castHost{s} }

func (h castHost) Name() string { return h.s.Settings.Get().TVName }

func (h castHost) PlayMedia(u, title, artwork, from string) error {
	s := h.s
	if title == "" {
		if pu, err := url.Parse(u); err == nil {
			title = path.Base(pu.Path)
		}
	}
	s.wakeTV()
	if err := s.Player.Play(player.Request{URL: u, Title: title, Artwork: artwork}); err != nil {
		return err
	}
	s.Bus.Publish("cast", map[string]string{"from": from, "title": title, "via": "DLNA"})
	return nil
}
func (h castHost) Pause()           { _ = h.s.Player.Pause() }
func (h castHost) Resume()          { _ = h.s.Player.Command("set_property", "pause", false) }
func (h castHost) Stop()            { h.s.Player.Stop() }
func (h castHost) Seek(sec float64) { _ = h.s.Player.Command("seek", sec, "absolute") }
func (h castHost) Status() (string, float64, float64) {
	n, ok := h.s.Player.Now()
	switch {
	case !ok:
		if sp := h.s.spotifyNow(); sp.Active { // music from Spotify Connect counts too
			return map[bool]string{true: "PLAYING", false: "PAUSED_PLAYBACK"}[sp.Playing], sp.Position, sp.Duration
		}
		return "STOPPED", 0, 0
	case n.Paused:
		return "PAUSED_PLAYBACK", n.Position, n.Duration
	}
	return "PLAYING", n.Position, n.Duration
}
func (h castHost) NowInfo() (string, string, string) {
	if sp := h.s.spotifyNow(); sp.Active && sp.Title != "" {
		return sp.Title, sp.Artists, sp.Cover
	}
	if n, ok := h.s.Player.Now(); ok {
		art := n.Artwork
		if !strings.HasPrefix(art, "http") { // Hearth's own image proxy needs pairing
			art = ""
		}
		return n.Title, "", art
	}
	return "", "", ""
}
func (h castHost) Volume() (int, bool) {
	st, err := audio.Get(context.Background())
	if err != nil {
		return 50, false
	}
	return st.Volume, st.Muted
}
func (h castHost) SetVolume(v int) {
	if !h.s.Dev {
		_ = audio.SetVolume(context.Background(), v)
	}
}
func (h castHost) SetMute(m bool) {
	if !h.s.Dev {
		_ = audio.SetMute(context.Background(), m)
	}
}
func (h castHost) OpenYouTube(params string) error {
	s := h.s
	s.wakeTV()
	if err := s.openApp("youtube", "https://www.youtube.com/tv?"+params); err != nil {
		return err
	}
	s.Bus.Publish("cast", map[string]string{"from": "A phone", "title": "YouTube", "via": "YouTube app"})
	return nil
}
func (h castHost) YouTubeRunning() bool { return slices.Contains(h.s.Launcher.Running(), "youtube") }
func (h castHost) CloseYouTube() {
	h.s.Launcher.Close("youtube")
	_ = h.s.Launcher.Home()
}

// Allow applies Settings → Casting → Guests to a device that wants to cast. Paired phones
// are always welcome. "ask" puts the question on the TV and waits up to 30 s for an answer.
func (h castHost) Allow(ip, who string) bool {
	s := h.s
	guests := s.Settings.Get().Casting.Guests
	s.castMu.Lock()
	known := !s.phoneIPs[ip].IsZero()
	decided, answered := s.castDecided[ip]
	s.castMu.Unlock()
	switch {
	case guests == "allow" || known:
		return true
	case answered:
		return decided
	case guests == "block":
		return false
	}
	id := fmt.Sprintf("%x", time.Now().UnixNano())
	ch := make(chan bool, 1)
	s.castMu.Lock()
	if s.castAsks == nil {
		s.castAsks = map[string]chan bool{}
	}
	s.castAsks[id] = ch
	s.castMu.Unlock()
	defer func() {
		s.castMu.Lock()
		delete(s.castAsks, id)
		s.castMu.Unlock()
	}()
	s.Bus.Publish("cast-ask", map[string]string{"id": id, "who": who, "ip": ip})
	select {
	case ok := <-ch:
		s.castMu.Lock()
		if s.castDecided == nil {
			s.castDecided = map[string]bool{}
		}
		s.castDecided[ip] = ok // until Hearth restarts
		s.castMu.Unlock()
		return ok
	case <-time.After(30 * time.Second):
		return false
	}
}

// castAnswer: the TV's answer to "may this device cast?".
func (s *Server) castAnswer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID    string
		Allow bool
	}
	if !readJSON(w, r, &req) {
		return
	}
	s.castMu.Lock()
	ch := s.castAsks[req.ID]
	s.castMu.Unlock()
	if ch != nil {
		select {
		case ch <- req.Allow:
		default:
		}
	}
	ok(w)
}

// seenPhone remembers where a paired phone is, so its casts need no question.
func (s *Server) seenPhone(r *http.Request) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return
	}
	s.castMu.Lock()
	if s.phoneIPs == nil {
		s.phoneIPs = map[string]time.Time{}
	}
	s.phoneIPs[host] = time.Now()
	s.castMu.Unlock()
}
