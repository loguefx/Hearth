// Package watch keeps the on-device "Continue watching" history for apps that
// can't report it themselves (web apps via the tracking extension, local files).
package watch

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"hearth/internal/config"
)

// Entry is one Continue-watching tile.
type Entry struct {
	ID        string    `json:"id"`
	AppID     string    `json:"appId"`
	Title     string    `json:"title"`    // show or movie name
	Subtitle  string    `json:"subtitle"` // "S4 · E3 · Chapter Three" etc.
	URL       string    `json:"url"`      // deep link that resumes this exact item
	ShowURL   string    `json:"showUrl,omitempty"`
	Artwork   string    `json:"artwork,omitempty"`
	Position  float64   `json:"position"`
	Duration  float64   `json:"duration"`
	Live      bool      `json:"live,omitempty"`
	Exact     bool      `json:"exact"`  // true when we know the episode; false = fallback to show page
	Source    string    `json:"source"` // web | local | jellyfin
	ItemID    string    `json:"itemId,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (e Entry) Finished() bool {
	return !e.Live && e.Duration > 60 && e.Position/e.Duration >= 0.95
}

type Store struct {
	mu      sync.Mutex
	path    string
	entries map[string]Entry
}

func Open(path string) (*Store, error) {
	s := &Store{path: path, entries: map[string]Entry{}}
	if b, err := os.ReadFile(path); err == nil {
		var list []Entry
		if err := json.Unmarshal(b, &list); err == nil {
			for _, e := range list {
				s.entries[e.ID] = e
			}
		}
	}
	return s, nil
}

// Switch moves the store to another file (another Hearth profile's history): what's in
// memory is saved to the old file, then the new one is loaded.
func (s *Store) Switch(path string) {
	next := map[string]Entry{}
	if b, err := os.ReadFile(path); err == nil {
		var list []Entry
		if err := json.Unmarshal(b, &list); err == nil {
			for _, e := range list {
				next[e.ID] = e
			}
		}
	}
	s.mu.Lock()
	s.path, s.entries = path, next
	s.mu.Unlock()
}

// Key identifies a show within an app, so each service keeps its own tile per show.
func Key(appID, title string) string {
	h := sha1.Sum([]byte(appID + "\x00" + strings.ToLower(strings.TrimSpace(title))))
	return appID + "-" + hex.EncodeToString(h[:6])
}

// Upsert records progress. A finished item is removed from the row.
func (s *Store) Upsert(e Entry) {
	if e.ID == "" {
		e.ID = Key(e.AppID, e.Title)
	}
	e.UpdatedAt = time.Now()
	s.mu.Lock()
	if prev, ok := s.entries[e.ID]; ok {
		if e.Artwork == "" {
			e.Artwork = prev.Artwork
		}
		if e.ShowURL == "" {
			e.ShowURL = prev.ShowURL
		}
	}
	if e.Finished() {
		delete(s.entries, e.ID)
	} else {
		s.entries[e.ID] = e
	}
	s.mu.Unlock()
	s.save()
}

func (s *Store) Get(id string) (Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[id]
	return e, ok
}

func (s *Store) Remove(id string) {
	s.mu.Lock()
	delete(s.entries, id)
	s.mu.Unlock()
	s.save()
}

// Clear removes everything, or only one app's entries when appID != "".
func (s *Store) Clear(appID string) {
	s.mu.Lock()
	for id, e := range s.entries {
		if appID == "" || e.AppID == appID {
			delete(s.entries, id)
		}
	}
	s.mu.Unlock()
	s.save()
}

func (s *Store) List() []Entry {
	s.mu.Lock()
	out := make([]Entry, 0, len(s.entries))
	for _, e := range s.entries {
		out = append(out, e)
	}
	s.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out
}

func (s *Store) save() {
	_ = config.WriteJSON(s.path, s.List())
}
