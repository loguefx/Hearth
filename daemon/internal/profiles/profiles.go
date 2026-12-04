// Package profiles: Hearth's own users ("Who's watching?"). A profile is a person in this
// home, not an account in any app: each has its own Continue watching, its own sign-ins
// to web apps, and may link its own Jellyfin login. The first profile ("default") keeps
// the data paths Hearth used before profiles existed.
package profiles

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"hearth/internal/config"
)

const Default = "default"

type Profile struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"` // avatar colour, e.g. "#7AA2FF"
	// Jellyfin login linked to this profile. The *current* profile's login lives in the
	// main settings (where the rest of Hearth reads it); it's stored here while another
	// profile is in use.
	Jellyfin config.Jellyfin `json:"jellyfin"`
	// Last change to the name or colour (the newest wins between TVs in the house).
	UpdatedAt time.Time `json:"updatedAt"`
}

// Shared is a profile as the other TVs in the house see it (no sign-ins).
type Shared struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Color     string    `json:"color"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Public is a profile without secrets.
type Public struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Color        string `json:"color"`
	JellyfinUser string `json:"jellyfinUser,omitempty"`
}

type file struct {
	Current  string               `json:"current"`
	Profiles []Profile            `json:"profiles"`
	Removed  map[string]time.Time `json:"removed,omitempty"` // removed profiles (synced)
}

type Store struct {
	mu  sync.Mutex
	dir string // data directory
	f   file
}

// Colors offered for avatars.
var Colors = []string{"#7AA2FF", "#FF7AA8", "#FFB547", "#5FD68E", "#B18CFF", "#4FD1D9", "#FF8A5C", "#E8E8E8"}

func Open(dataDir string) *Store {
	s := &Store{dir: dataDir}
	if b, err := os.ReadFile(s.path()); err == nil {
		_ = json.Unmarshal(b, &s.f)
	}
	if len(s.f.Profiles) == 0 {
		s.f = file{Current: Default, Profiles: []Profile{{ID: Default, Name: "Me", Color: Colors[0]}}}
	}
	if s.find(s.f.Current) < 0 {
		s.f.Current = s.f.Profiles[0].ID
	}
	return s
}

func (s *Store) path() string { return filepath.Join(s.dir, "profiles.json") }
func (s *Store) save()        { _ = config.WriteJSON(s.path(), s.f) }

func (s *Store) find(id string) int {
	for i, p := range s.f.Profiles {
		if p.ID == id {
			return i
		}
	}
	return -1
}

func (s *Store) Current() Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.f.Profiles[s.find(s.f.Current)]
}

func (s *Store) Get(id string) (Profile, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.find(id); i >= 0 {
		return s.f.Profiles[i], true
	}
	return Profile{}, false
}

func (s *Store) List() []Public {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Public, 0, len(s.f.Profiles))
	for _, p := range s.f.Profiles {
		out = append(out, Public{p.ID, p.Name, p.Color, p.Jellyfin.UserName})
	}
	return out
}

func cleanName(n string) (string, error) {
	n = strings.TrimSpace(n)
	if n == "" {
		return "", errors.New("a profile needs a name")
	}
	if r := []rune(n); len(r) > 24 {
		n = string(r[:24])
	}
	return n, nil
}

func (s *Store) Add(name, color string) (Profile, error) {
	name, err := cleanName(name)
	if err != nil {
		return Profile{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.f.Profiles) >= 8 {
		return Profile{}, errors.New("up to 8 profiles")
	}
	if color == "" {
		color = Colors[len(s.f.Profiles)%len(Colors)]
	}
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	p := Profile{ID: hex.EncodeToString(b), Name: name, Color: color, UpdatedAt: time.Now()}
	s.f.Profiles = append(s.f.Profiles, p)
	s.save()
	return p, nil
}

// Update renames / recolours a profile ("" leaves a field as it is).
func (s *Store) Update(id, name, color string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.find(id)
	if i < 0 {
		return errors.New("no such profile")
	}
	if name != "" {
		n, err := cleanName(name)
		if err != nil {
			return err
		}
		s.f.Profiles[i].Name = n
	}
	if color != "" {
		s.f.Profiles[i].Color = color
	}
	s.f.Profiles[i].UpdatedAt = time.Now()
	s.save()
	return nil
}

// SetJellyfin stores a (not current) profile's Jellyfin login.
func (s *Store) SetJellyfin(id string, j config.Jellyfin) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.find(id); i >= 0 {
		s.f.Profiles[i].Jellyfin = j
		s.save()
	}
}

func (s *Store) SetCurrent(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.find(id) >= 0 {
		s.f.Current = id
		s.save()
	}
}

// Remove deletes a profile and its data. The profile in use and the last one can't go.
func (s *Store) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.find(id)
	switch {
	case i < 0:
		return errors.New("no such profile")
	case id == s.f.Current:
		return errors.New("switch to another profile first")
	case len(s.f.Profiles) == 1:
		return errors.New("Hearth needs at least one profile")
	}
	s.f.Profiles = append(s.f.Profiles[:i], s.f.Profiles[i+1:]...)
	if s.f.Removed == nil {
		s.f.Removed = map[string]time.Time{}
	}
	s.f.Removed[id] = time.Now()
	s.save()
	if id != Default {
		_ = os.RemoveAll(s.UserDir(id))
	}
	return nil
}

// UserDir holds a profile's own data (not the default profile, which uses the old paths).
func (s *Store) UserDir(id string) string { return filepath.Join(s.dir, "users", id) }

// WatchFile is the profile's Continue-watching history.
func (s *Store) WatchFile(id string) string {
	if id == Default {
		return filepath.Join(s.dir, "watch.json")
	}
	return filepath.Join(s.UserDir(id), "watch.json")
}

// AppData is where the profile's web apps keep their sign-ins.
func (s *Store) AppData(id string) string {
	if id == Default {
		return filepath.Join(s.dir, "profiles")
	}
	return filepath.Join(s.UserDir(id), "apps")
}

// Snapshot is what to share with the other TVs in the house.
func (s *Store) Snapshot() ([]Shared, map[string]time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Shared, 0, len(s.f.Profiles))
	for _, p := range s.f.Profiles {
		out = append(out, Shared{p.ID, p.Name, p.Color, p.UpdatedAt})
	}
	return out, maps.Clone(s.f.Removed)
}

// Merge takes another TV's profiles: new people appear, the newest name/colour wins, and a
// removal wins over anything older (never the profile in use here, or the last one).
func (s *Store) Merge(shared []Shared, removed map[string]time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	if s.f.Removed == nil {
		s.f.Removed = map[string]time.Time{}
	}
	for id, t := range removed {
		i := s.find(id)
		if i >= 0 && id != s.f.Current && len(s.f.Profiles) > 1 && !s.f.Profiles[i].UpdatedAt.After(t) {
			s.f.Profiles = append(s.f.Profiles[:i], s.f.Profiles[i+1:]...)
			if id != Default {
				_ = os.RemoveAll(s.UserDir(id))
			}
			changed = true
		}
		if old, ok := s.f.Removed[id]; !ok || t.After(old) {
			s.f.Removed[id] = t
			changed = true
		}
	}
	for _, p := range shared {
		if t, ok := s.f.Removed[p.ID]; ok && !p.UpdatedAt.After(t) {
			continue
		}
		i := s.find(p.ID)
		switch {
		case i < 0:
			if len(s.f.Profiles) < 8 {
				s.f.Profiles = append(s.f.Profiles, Profile{ID: p.ID, Name: p.Name, Color: p.Color, UpdatedAt: p.UpdatedAt})
				delete(s.f.Removed, p.ID)
				changed = true
			}
		case p.UpdatedAt.After(s.f.Profiles[i].UpdatedAt):
			s.f.Profiles[i].Name, s.f.Profiles[i].Color, s.f.Profiles[i].UpdatedAt = p.Name, p.Color, p.UpdatedAt
			changed = true
		}
	}
	if changed {
		s.save()
	}
	return changed
}
