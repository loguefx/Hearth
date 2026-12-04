// Package peers: the other Hearth TVs in the house. Linked once (a code shown on the other
// TV, like pairing a phone), they share profiles and Continue watching and can hand what's
// playing over to each other. No cloud: they talk directly on the home network.
package peers

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"hearth/internal/config"
)

// SearchTarget is how Hearth TVs announce themselves (SSDP).
const SearchTarget = "urn:hearth-tv:device:tv:1"

// HelloPath answers "who are you" without pairing.
const HelloPath = "/api/peer/hello"

type Peer struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	URL   string `json:"url"`   // http://192.168.1.20 (its address changes now and then)
	Token string `json:"token"` // our pairing with it
}

// Hello is what a TV says about itself.
type Hello struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	URL     string `json:"url,omitempty"`
}

type Store struct {
	mu    sync.Mutex
	path  string
	self  string
	peers []Peer
	http  *http.Client
}

func Open(dataDir string) *Store {
	s := &Store{path: filepath.Join(dataDir, "peers.json"), http: &http.Client{Timeout: 8 * time.Second}}
	if b, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(b, &s.peers)
	}
	idFile := filepath.Join(dataDir, "hearth-id")
	if b, err := os.ReadFile(idFile); err == nil && len(bytes.TrimSpace(b)) == 16 {
		s.self = string(bytes.TrimSpace(b))
	} else {
		r := make([]byte, 8)
		_, _ = rand.Read(r)
		s.self = hex.EncodeToString(r)
		_ = os.WriteFile(idFile, []byte(s.self), 0o600)
	}
	return s
}

// Self is this TV's id.
func (s *Store) Self() string { return s.self }

func (s *Store) List() []Peer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Peer(nil), s.peers...)
}

func (s *Store) Get(id string) (Peer, bool) {
	for _, p := range s.List() {
		if p.ID == id {
			return p, true
		}
	}
	return Peer{}, false
}

// Put adds or updates a peer.
func (s *Store) Put(p Peer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.peers {
		if s.peers[i].ID == p.ID {
			s.peers[i] = p
			_ = config.WriteJSON(s.path, s.peers)
			return
		}
	}
	s.peers = append(s.peers, p)
	_ = config.WriteJSON(s.path, s.peers)
}

// Moved records a linked TV's new address (found again on the network).
func (s *Store) Moved(id, url, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.peers {
		if s.peers[i].ID == id && (s.peers[i].URL != url || s.peers[i].Name != name) {
			s.peers[i].URL, s.peers[i].Name = url, name
			_ = config.WriteJSON(s.path, s.peers)
		}
	}
}

func (s *Store) Remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.peers {
		if s.peers[i].ID == id {
			s.peers = append(s.peers[:i], s.peers[i+1:]...)
			break
		}
	}
	_ = config.WriteJSON(s.path, s.peers)
}

// Call makes a request to a TV: with our pairing token (token "" for public calls). out may
// be nil. Returns the response cookies too (pairing hands its token out as one).
func (s *Store) Call(ctx context.Context, base, token, method, path string, body, out any) ([]*http.Cookie, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(base, "/")+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.AddCookie(&http.Cookie{Name: "sb_token", Value: token})
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("can't reach that TV")
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var e struct{ Error string }
		_ = json.NewDecoder(resp.Body).Decode(&e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return nil, errors.New(e.Error)
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return nil, err
		}
	}
	return resp.Cookies(), nil
}

// TokenFrom picks the pairing token out of a pairing response's cookies.
func TokenFrom(cookies []*http.Cookie) string {
	for _, c := range cookies {
		if c.Name == "sb_token" {
			return c.Value
		}
	}
	return ""
}

// Discover finds the Hearth TVs on the network (other than this one) in about two seconds.
func (s *Store) Discover(ctx context.Context) []Hello {
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return nil
	}
	defer conn.Close()
	group := &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}
	msg := "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 1\r\nST: " + SearchTarget + "\r\n\r\n"
	for i := 0; i < 2; i++ {
		_, _ = conn.WriteToUDP([]byte(msg), group)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	locations := map[string]bool{}
	buf := make([]byte, 2048)
	for {
		n, _, err := conn.ReadFromUDP(buf)
		if err != nil {
			break
		}
		resp, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(buf[:n])), nil)
		if err != nil {
			continue
		}
		if loc := resp.Header.Get("Location"); strings.HasSuffix(loc, HelloPath) {
			locations[strings.TrimSuffix(loc, HelloPath)] = true
		}
	}
	var out []Hello
	for base := range locations {
		var h Hello
		hctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		_, err := s.Call(hctx, base, "", "GET", HelloPath, nil, &h)
		cancel()
		if err == nil && h.ID != "" && h.ID != s.self {
			h.URL = base
			out = append(out, h)
		}
	}
	return out
}
