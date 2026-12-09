// Package profiles: Hearth's own users ("Who's watching?"). A profile is a person in this
// home, not an account in any app: each has its own Continue watching, its own sign-ins
// to web apps, and may link its own Jellyfin login. The first profile ("default") keeps
// the data paths Hearth used before profiles existed.
package profiles

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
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
	Rules
}

// Rules: what a kids profile may do, and whether a profile is locked. Kept on this TV.
type Rules struct {
	Kids         bool     `json:"kids"`
	Locked       bool     `json:"locked"`                 // switching to it needs the parent PIN
	Apps         []string `json:"apps,omitempty"`         // kids: the apps it may open
	MaxAge       int      `json:"maxAge,omitempty"`       // kids: Jellyfin ratings up to this age (0 = any)
	DailyMinutes int      `json:"dailyMinutes,omitempty"` // kids: watching time a day (0 = no limit)
	// Bedtime: from Bedtime until WakeUp ("20:00", "07:00"; local time) nothing plays.
	Bedtime string `json:"bedtime,omitempty"`
	WakeUp  string `json:"wakeUp,omitempty"`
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
	Rules
	UsedToday int  `json:"usedToday"` // minutes watched today
	Allowed   int  `json:"allowed"`   // minutes allowed today (with extra time given); 0 = no limit
	Asleep    bool `json:"asleep"`    // kids: it's bedtime now
}

type file struct {
	Current  string               `json:"current"`
	Profiles []Profile            `json:"profiles"`
	Removed  map[string]time.Time `json:"removed,omitempty"` // removed profiles (synced)
	// The household's parent PIN: "salt:sha256(salt+pin)" in hex; "" = none.
	PIN string `json:"pin,omitempty"`
	// Minutes watched and extra minutes given, per profile, per day ("2026-12-04").
	Used  map[string]map[string]int `json:"used,omitempty"`
	Extra map[string]map[string]int `json:"extra,omitempty"`
	// Staying up: a parent let a kids profile watch past bedtime until then.
	Late map[string]time.Time `json:"late,omitempty"`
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
	day := Today()
	for _, p := range s.f.Profiles {
		pub := Public{ID: p.ID, Name: p.Name, Color: p.Color, JellyfinUser: p.Jellyfin.UserName, Rules: p.Rules}
		pub.UsedToday = s.f.Used[p.ID][day]
		if p.Kids && p.DailyMinutes > 0 {
			pub.Allowed = p.DailyMinutes + s.f.Extra[p.ID][day]
		}
		pub.Asleep = s.asleepLocked(p, Now())
		out = append(out, pub)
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

// ---------- kids profiles and the parent PIN ----------

// Today is the date the daily limits count by (local time).
var Today = func() string { return time.Now().Format("2006-01-02") }

// Now is the time used for bedtimes (tests set it).
var Now = time.Now

// clockMinutes: "20:30" → 1230.
func clockMinutes(hhmm string) (int, bool) {
	t, err := time.Parse("15:04", strings.TrimSpace(hhmm))
	if err != nil {
		return 0, false
	}
	return t.Hour()*60 + t.Minute(), true
}

// InBedtime: now is between bedtime and wake-up (which may be the next morning).
func InBedtime(r Rules, now time.Time) bool {
	if !r.Kids || r.Bedtime == "" {
		return false
	}
	bed, ok1 := clockMinutes(r.Bedtime)
	wake, ok2 := clockMinutes(r.WakeUp)
	if !ok1 || !ok2 || bed == wake {
		return false
	}
	m := now.Hour()*60 + now.Minute()
	if bed < wake {
		return m >= bed && m < wake
	}
	return m >= bed || m < wake
}

// MinutesToBedtime: minutes from now until bedtime starts (-1 = no bedtime).
func MinutesToBedtime(r Rules, now time.Time) int {
	if !r.Kids || r.Bedtime == "" {
		return -1
	}
	bed, ok := clockMinutes(r.Bedtime)
	if !ok {
		return -1
	}
	return ((bed-(now.Hour()*60+now.Minute()))%1440 + 1440) % 1440
}

func (s *Store) asleepLocked(p Profile, now time.Time) bool {
	return InBedtime(p.Rules, now) && !now.Before(s.f.Late[p.ID])
}

// Asleep: it's bedtime for id now (and no parent let them stay up).
func (s *Store) Asleep(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.find(id)
	return i >= 0 && s.asleepLocked(s.f.Profiles[i], Now())
}

// StayUp lets id watch past bedtime for a while.
func (s *Store) StayUp(id string, d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f.Late == nil {
		s.f.Late = map[string]time.Time{}
	}
	s.f.Late[id] = Now().Add(d)
	s.save()
}

func hashPIN(salt, pin string) string {
	h := sha256.Sum256([]byte(salt + pin))
	return hex.EncodeToString(h[:])
}

// ValidPIN: four to eight digits.
func ValidPIN(pin string) bool {
	if len(pin) < 4 || len(pin) > 8 {
		return false
	}
	for _, r := range pin {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// HasPIN reports whether a parent PIN is set.
func (s *Store) HasPIN() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.f.PIN != ""
}

// CheckPIN: pin is the parent PIN.
func (s *Store) CheckPIN(pin string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	salt, want, ok := strings.Cut(s.f.PIN, ":")
	return ok && subtle.ConstantTimeCompare([]byte(hashPIN(salt, pin)), []byte(want)) == 1
}

// SetPIN sets the parent PIN ("" removes it, and with it the profile locks' effect).
func (s *Store) SetPIN(pin string) error {
	if pin != "" && !ValidPIN(pin) {
		return errors.New("a PIN is 4 to 8 digits")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if pin == "" {
		s.f.PIN = ""
	} else {
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		salt := hex.EncodeToString(b)
		s.f.PIN = salt + ":" + hashPIN(salt, pin)
	}
	s.save()
	return nil
}

// SetRules changes a profile's kids settings and lock.
func (s *Store) SetRules(id string, r Rules) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.find(id)
	if i < 0 {
		return errors.New("no such profile")
	}
	if r.Kids {
		r.Locked = false // a kids profile is the one people leave, not the one that's locked
	}
	r.MaxAge = max(0, min(r.MaxAge, 18))
	r.DailyMinutes = max(0, min(r.DailyMinutes, 24*60))
	if r.Bedtime != "" {
		if _, ok := clockMinutes(r.Bedtime); !ok {
			return errors.New("bedtime should look like 20:00")
		}
		if _, ok := clockMinutes(r.WakeUp); !ok {
			r.WakeUp = "07:00"
		}
	} else {
		r.WakeUp = ""
	}
	s.f.Profiles[i].Rules = r
	s.save()
	return nil
}

// AddMinute counts a minute of watching for id today and reports the minutes left today
// (-1 = no limit).
func (s *Store) AddMinute(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	day := Today()
	if s.f.Used == nil {
		s.f.Used = map[string]map[string]int{}
	}
	if s.f.Used[id] == nil || len(s.f.Used[id]) > 0 && s.f.Used[id][day] == 0 {
		s.f.Used[id] = map[string]int{} // a new day: forget the old ones
	}
	s.f.Used[id][day]++
	s.save()
	return s.leftLocked(id, day)
}

// Left is the minutes id may still watch today (-1 = no limit).
func (s *Store) Left(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.leftLocked(id, Today())
}

func (s *Store) leftLocked(id, day string) int {
	i := s.find(id)
	if i < 0 || !s.f.Profiles[i].Kids || s.f.Profiles[i].DailyMinutes == 0 {
		return -1
	}
	return max(0, s.f.Profiles[i].DailyMinutes+s.f.Extra[id][day]-s.f.Used[id][day])
}

// Extend gives id more minutes today.
func (s *Store) Extend(id string, minutes int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	day := Today()
	if s.f.Extra == nil {
		s.f.Extra = map[string]map[string]int{}
	}
	if s.f.Extra[id] == nil || s.f.Extra[id][day] == 0 {
		s.f.Extra[id] = map[string]int{}
	}
	s.f.Extra[id][day] += minutes
	s.save()
}

// RatingAge is the age a film or TV rating is meant for (US ratings, as Jellyfin's own
// "MaxOfficialRating" orders them); ok is false for unknown or missing ratings.
func RatingAge(r string) (age int, ok bool) {
	r = strings.ToUpper(strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(r, "US-"), "us-")))
	ages := map[string]int{
		"G": 0, "TV-Y": 0, "TV-G": 0, "E": 0, "APPROVED": 0,
		"TV-Y7": 7, "TV-Y7-FV": 7,
		"PG": 10, "TV-PG": 10,
		"PG-13": 13, "TV-14": 14,
		"R": 17, "TV-MA": 17, "NC-17": 18, "X": 18, "XXX": 18,
	}
	age, ok = ages[r]
	return age, ok
}

// JellyfinRating is the rating Jellyfin is asked to stay at or under for maxAge.
func JellyfinRating(maxAge int) string {
	switch {
	case maxAge <= 0:
		return ""
	case maxAge < 7:
		return "G"
	case maxAge < 10:
		return "TV-Y7"
	case maxAge < 13:
		return "PG"
	case maxAge < 14:
		return "PG-13"
	case maxAge < 17:
		return "TV-14"
	}
	return "R"
}
