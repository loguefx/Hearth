// Package config holds persistent user settings.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

type CEC struct {
	Enabled             bool   `json:"enabled"`
	PowerOnTV           bool   `json:"powerOnTV"`           // turn the TV on at boot and when a cast arrives
	SwitchInput         bool   `json:"switchInput"`         // make Hearth the active TV input on launch/cast
	PauseOnTVOff        bool   `json:"pauseOnTVOff"`        // pause playback when the TV goes to standby
	StandbyTVOnPowerOff bool   `json:"standbyTVOnPowerOff"` // turn the TV off when Hearth powers off
	VolumeViaTV         bool   `json:"volumeViaTV"`         // send volume keys to the TV / AV receiver
	Device              string `json:"device"`              // e.g. /dev/cec0; empty = auto
}

type Casting struct {
	YouTube  bool   `json:"youtube"`
	AirPlay  bool   `json:"airplay"`
	DLNA     bool   `json:"dlna"`
	Jellyfin bool   `json:"jellyfin"`
	Spotify  bool   `json:"spotify"` // Spotify Connect (librespot)
	Guests   string `json:"guests"`  // ask | allow | block
}

// Display holds the chosen screen mode; "" means automatic (the TV's preferred mode).
type Display struct {
	Mode      string `json:"mode"`
	MatchRate bool   `json:"matchRate"` // switch the refresh rate to the video's (24p films at 24 Hz)
	HDR       bool   `json:"hdr"`       // turn on HDR for HDR videos where the system can
}

// Standby: instead of switching off, Hearth rests with the screen off and wakes instantly.
type Standby struct {
	WithTV    bool `json:"withTV"`    // go into standby when the TV turns off (CEC)
	IdleHours int  `json:"idleHours"` // on Home with nothing pressed this long; 0 = never
	DeepMins  int  `json:"deepMins"`  // PCs: suspend to RAM after this long in standby; 0 = never
}

type Updates struct {
	Auto    bool   `json:"auto"`    // install automatically when the TV is idle
	Channel string `json:"channel"` // stable | beta
	Feed    string `json:"feed"`    // override the build's default feed URL
}

type Jellyfin struct {
	Server   string `json:"server"`
	UserID   string `json:"userId"`
	UserName string `json:"userName"`
	Token    string `json:"token"`
	DeviceID string `json:"deviceId"`
}

type Settings struct {
	SetupDone   bool   `json:"setupDone"`
	Language    string `json:"language"`
	TVName      string `json:"tvName"`
	Theme       string `json:"theme"`       // dark | light
	Accent      string `json:"accent"`      // "" (the theme's own) | blue | violet | rose | amber | green | teal
	ArtTint     bool   `json:"artTint"`     // tint the accent from the artwork in view
	Screensaver int    `json:"screensaver"` // minutes idle before it starts; 0 = never
	// ScreensaverStyle: "" artwork from the library, "fire" a fireplace, "fire-sound" with its crackle.
	ScreensaverStyle string     `json:"screensaverStyle"`
	ProfilesAsk      bool       `json:"profilesAsk"` // "Who's watching?" when Hearth starts (with 2+ profiles)
	TMDBKey          string     `json:"tmdbKey"`     // themoviedb.org key: Search finds films and shows on any service
	TMDBSet          bool       `json:"tmdbSet"`     // (sent to the interface instead of the key)
	Region           string     `json:"region"`      // country for "which service has it", e.g. "US"
	Overscan         int        `json:"overscan"`    // % trimmed from each edge for TVs that crop the picture (0–6)
	ReduceMotion     bool       `json:"reduceMotion"`
	NavSound         bool       `json:"navSound"`
	Passthrough      bool       `json:"passthrough"` // surround formats go to the TV / receiver undecoded
	Installed        []string   `json:"installed"`   // app ids in Home order
	Hidden           []string   `json:"hidden"`
	Sources          []string   `json:"sources"` // extra catalog URLs
	MediaDirs        []string   `json:"mediaDirs"`
	Shares           []ShareDef `json:"shares"` // network folders (SMB / NFS), read-only
	Tuners           []string   `json:"tuners"` // HDHomeRun addresses added by hand
	// PartyAddress: where friends reach this TV's Watch together from the internet (your
	// homelab's HTTPS name for it, e.g. https://party.example.net), "" = not set up.
	PartyAddress string `json:"partyAddress"`
	// RemoteAddress: the phone remote's https address through your homelab (e.g.
	// https://tv.home.example.net), keep it on your home network; "" = plain http by IP.
	RemoteAddress string `json:"remoteAddress"`
	// Channels: Hearth Channels, the Jellyfin library as always-on channels.
	Channels []ChannelDef `json:"channels"`
	// FreeTV: free channels broadcasters stream themselves (iptv-org), for this country code
	// ("us", "gb"…); "" = off. Lists: your own M3U playlists of live channels.
	FreeTV string    `json:"freeTV"`
	Lists  []ListDef `json:"lists"`
	// SoundDelay: how late this TV's speakers play (ms), set in a Watch together sound
	// check; nil = what the TV reports over HDMI.
	SoundDelay     *int          `json:"soundDelay,omitempty"`
	HistoryEnabled bool          `json:"historyEnabled"`
	HistoryOff     []string      `json:"historyOff"` // app ids excluded from watch history
	ShowLibraryRow bool          `json:"showLibraryRow"`
	MaxRunningApps int           `json:"maxRunningApps"`
	CEC            CEC           `json:"cec"`
	Casting        Casting       `json:"casting"`
	Display        Display       `json:"display"`
	Standby        Standby       `json:"standby"`
	Jellyfin       Jellyfin      `json:"jellyfin"`
	Updates        Updates       `json:"updates"`
	HomeAssistant  HomeAssistant `json:"homeAssistant"`
	Accessibility  Accessibility `json:"accessibility"`
}

// ShareDef: a network folder Local Files shows. Its password (SMB) is kept in a file of
// its own (shares/<id>.cred), never in the settings.
type ShareDef struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`   // smb | nfs
	Server string `json:"server"` // host name or address
	Path   string `json:"path"`   // SMB share (and folder) or NFS export
	User   string `json:"user"`   // SMB user name; "" = guest
}

// Accessibility: easier to see, hear and read.
type Accessibility struct {
	TextSize     string `json:"textSize"`     // "" normal | large | larger (everything grows with it)
	HighContrast bool   `json:"highContrast"` // black and white with a bright yellow focus
	Speak        bool   `json:"speak"`        // read out what's focused and messages
	SpeakRate    int    `json:"speakRate"`    // words a minute, 0 = 170
	// Subtitles in Hearth's player (Jellyfin, files, Live TV, Channels).
	SubSize   int    `json:"subSize"`   // % of normal, 0 = 100
	SubStyle  string `json:"subStyle"`  // "" outline | box (on a dark band) | yellow
	SubAlways bool   `json:"subAlways"` // turn subtitles on whenever a video has them
}

// HomeAssistant: a webhook Hearth calls when what the TV is doing changes.
type HomeAssistant struct {
	Webhook string `json:"webhook"`
}

func Defaults() Settings {
	home, _ := os.UserHomeDir()
	return Settings{
		Language:       "en-US",
		TVName:         "Living Room",
		Theme:          "dark",
		Screensaver:    5,
		ProfilesAsk:    true,
		Region:         "US",
		Installed:      []string{},
		Hidden:         []string{},
		Sources:        []string{},
		MediaDirs:      []string{filepath.Join(home, "Videos"), "/media"},
		HistoryEnabled: true,
		HistoryOff:     []string{},
		MaxRunningApps: 2,
		CEC: CEC{
			Enabled: true, PowerOnTV: true, SwitchInput: true,
			PauseOnTVOff: true, StandbyTVOnPowerOff: false, VolumeViaTV: true,
		},
		Casting:     Casting{YouTube: true, AirPlay: true, DLNA: true, Jellyfin: true, Spotify: true, Guests: "ask"},
		Updates:     Updates{Auto: true, Channel: "stable"},
		Standby:     Standby{WithTV: true, IdleHours: 4, DeepMins: 30},
		Display:     Display{MatchRate: true, HDR: true},
		Passthrough: true,
	}
}

// Store is a thread-safe, file-backed settings store.
type Store struct {
	mu   sync.RWMutex
	path string
	s    Settings
	subs []func(Settings)
}

func Open(path string) (*Store, error) {
	st := &Store{path: path, s: Defaults()}
	b, err := os.ReadFile(path)
	if err == nil {
		if err := json.Unmarshal(b, &st.s); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return st, nil
}

// Get returns a deep copy of the current settings.
func (st *Store) Get() Settings {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return clone(st.s)
}

// Update applies fn to the settings and persists them.
func (st *Store) Update(fn func(*Settings) error) (Settings, error) {
	st.mu.Lock()
	next := clone(st.s)
	if err := fn(&next); err != nil {
		st.mu.Unlock()
		return st.s, err
	}
	if err := WriteJSON(st.path, next); err != nil {
		st.mu.Unlock()
		return st.s, err
	}
	st.s = next
	subs := append([]func(Settings){}, st.subs...)
	st.mu.Unlock()
	for _, f := range subs {
		f(clone(next))
	}
	return clone(next), nil
}

// OnChange registers a callback run after every successful update.
func (st *Store) OnChange(f func(Settings)) {
	st.mu.Lock()
	st.subs = append(st.subs, f)
	st.mu.Unlock()
}

func clone(s Settings) Settings {
	b, _ := json.Marshal(s)
	var out Settings
	_ = json.Unmarshal(b, &out)
	return out
}

// WriteJSON atomically writes v as indented JSON.
func WriteJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ChannelDef is one Hearth Channel: what it plays, and since when (the schedule repeats
// from Epoch, so every TV agrees on what's on).
type ChannelDef struct {
	ID      string   `json:"id"`
	Number  string   `json:"number"`
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`             // series | genre | movies | all
	Values  []string `json:"values,omitempty"` // series ids, or genre names
	Shuffle bool     `json:"shuffle"`
	Epoch   int64    `json:"epoch"` // unix seconds
}

// ListDef is a channel list added by hand (an M3U playlist and its XMLTV guide).
type ListDef struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	URL   string `json:"url"`
	Guide string `json:"guide,omitempty"`
}
