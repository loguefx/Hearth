// Package pair handles phone-remote pairing: a new phone must enter a 4-digit code shown on the TV.
package pair

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"sync"
	"time"

	"hearth/internal/config"
)

type Device struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Token    string    `json:"token"`
	Paired   time.Time `json:"paired"`
	LastSeen time.Time `json:"lastSeen"`
}

type pending struct {
	code     string
	name     string
	attempts int
	expires  time.Time
}

type Store struct {
	mu      sync.Mutex
	path    string
	devices []Device
	pending map[string]*pending
	invites map[string]time.Time // QR-code invites (secret → expiry), single use
}

func Open(path string) *Store {
	s := &Store{path: path, pending: map[string]*pending{}, invites: map[string]time.Time{}}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &s.devices)
	}
	return s
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Start begins pairing and returns (requestID, code). The caller shows code on the TV.
func (s *Store) Start(name string) (string, string) {
	n, _ := rand.Int(rand.Reader, big.NewInt(10000))
	code := fmt.Sprintf("%04d", n.Int64())
	id := randHex(8)
	if len(name) > 40 {
		name = name[:40]
	}
	s.mu.Lock()
	for k, p := range s.pending {
		if time.Now().After(p.expires) {
			delete(s.pending, k)
		}
	}
	s.pending[id] = &pending{code: code, name: name, expires: time.Now().Add(2 * time.Minute)}
	s.mu.Unlock()
	return id, code
}

// Finish checks the code and returns a long-lived token.
func (s *Store) Finish(id, code string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pending[id]
	if !ok || time.Now().After(p.expires) {
		return "", fmt.Errorf("pairing expired, start again")
	}
	p.attempts++
	if subtle.ConstantTimeCompare([]byte(p.code), []byte(code)) != 1 {
		if p.attempts >= 5 {
			delete(s.pending, id)
			return "", fmt.Errorf("too many wrong codes, start again")
		}
		return "", fmt.Errorf("wrong code")
	}
	delete(s.pending, id)
	d := Device{ID: randHex(6), Name: p.name, Token: randHex(24), Paired: time.Now(), LastSeen: time.Now()}
	s.devices = append(s.devices, d)
	_ = config.WriteJSON(s.path, s.devices)
	return d.Token, nil
}

// Invite makes a one-time secret for a QR code shown on the TV: scanning it pairs a phone
// without typing a code (seeing the TV screen is the proof, as with the code). 5 minutes.
func (s *Store) Invite() string {
	inv := randHex(16)
	s.mu.Lock()
	for k, exp := range s.invites {
		if time.Now().After(exp) {
			delete(s.invites, k)
		}
	}
	s.invites[inv] = time.Now().Add(5 * time.Minute)
	s.mu.Unlock()
	return inv
}

// Accept pairs a phone with an invite from Invite and returns its token.
func (s *Store) Accept(invite, name string) (string, error) {
	if len(name) > 40 {
		name = name[:40]
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var found string
	for k, exp := range s.invites {
		if subtle.ConstantTimeCompare([]byte(k), []byte(invite)) == 1 && time.Now().Before(exp) {
			found = k
		}
	}
	if found == "" {
		return "", fmt.Errorf("this code has expired: show a new one on the TV")
	}
	delete(s.invites, found)
	d := Device{ID: randHex(6), Name: name, Token: randHex(24), Paired: time.Now(), LastSeen: time.Now()}
	s.devices = append(s.devices, d)
	_ = config.WriteJSON(s.path, s.devices)
	return d.Token, nil
}

func (s *Store) Check(token string) (Device, bool) {
	if token == "" {
		return Device{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, d := range s.devices {
		if subtle.ConstantTimeCompare([]byte(d.Token), []byte(token)) == 1 {
			if time.Since(d.LastSeen) > time.Hour {
				s.devices[i].LastSeen = time.Now()
				_ = config.WriteJSON(s.path, s.devices)
			}
			return d, true
		}
	}
	return Device{}, false
}

type Public struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Paired   time.Time `json:"paired"`
	LastSeen time.Time `json:"lastSeen"`
}

func (s *Store) List() []Public {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Public, 0, len(s.devices))
	for _, d := range s.devices {
		out = append(out, Public{d.ID, d.Name, d.Paired, d.LastSeen})
	}
	return out
}

func (s *Store) Remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.devices[:0]
	for _, d := range s.devices {
		if d.ID != id {
			out = append(out, d)
		}
	}
	s.devices = out
	_ = config.WriteJSON(s.path, s.devices)
}
