package api

// Casting from phone apps into the native player.

import (
	"context"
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
			Playstate: func(cmd string, seek float64) { s.playerCommand(strings.ToLower(cmd), seek) },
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
	if a != "home" && a != "menu" {
		if app, ok := s.Catalog.Get(s.Launcher.Foreground()); ok && app.Kind == "leanback" {
			return
		}
	}
	s.Action(a)
}
