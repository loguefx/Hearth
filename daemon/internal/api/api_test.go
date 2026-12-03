package api

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"hearth/internal/catalog"
	"hearth/internal/events"
	"hearth/internal/pair"
)

func testServer(t *testing.T) (*Server, http.Handler) {
	cat, _ := catalog.New()
	s := &Server{
		Catalog: cat, Bus: events.New(), ExtKey: "extkey",
		Pairs: pair.Open(filepath.Join(t.TempDir(), "d.json")),
		UI:    fstest.MapFS{"index.html": {Data: []byte("tv")}, "remote.html": {Data: []byte("remote")}},
	}
	return s, s.Handler()
}

func do(h http.Handler, method, path, remote, host string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(`{"id":"x"}`))
	r.RemoteAddr, r.Host = remote, host
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAuth(t *testing.T) {
	_, h := testServer(t)
	json := map[string]string{"Content-Type": "application/json"}

	if w := do(h, "POST", "/api/home", "192.168.1.50:5000", "tv.local", json); w.Code != 401 {
		t.Errorf("LAN unpaired: got %d, want 401", w.Code)
	}
	if w := do(h, "POST", "/api/home", "127.0.0.1:5000", "127.0.0.1:7300", json); w.Code != 401 {
		t.Errorf("loopback without cookie/key: got %d, want 401", w.Code)
	}
	if w := do(h, "POST", "/api/home", "127.0.0.1:5000", "attacker.example:7300",
		map[string]string{"Content-Type": "application/json", "X-Hearth-Key": "extkey"}); w.Code != 401 {
		t.Errorf("DNS-rebound host: got %d, want 401", w.Code)
	}
	if w := do(h, "POST", "/api/home", "127.0.0.1:5000", "127.0.0.1:7300",
		map[string]string{"Content-Type": "text/plain", "X-Hearth-Key": "extkey"}); w.Code != 415 {
		t.Errorf("non-JSON POST: got %d, want 415", w.Code)
	}
	if w := do(h, "GET", "/", "192.168.1.50:5000", "tv.local", nil); w.Code != 302 || w.Header().Get("Location") != "/remote" {
		t.Errorf("phone opening / should be sent to /remote, got %d %q", w.Code, w.Header().Get("Location"))
	}
	w := do(h, "GET", "/", "127.0.0.1:5000", "127.0.0.1:7300", nil)
	if w.Code != 200 || !strings.Contains(w.Header().Get("Set-Cookie"), "sb_shell=") {
		t.Errorf("shell page should set the shell cookie, got %d %q", w.Code, w.Header().Get("Set-Cookie"))
	}
}

func TestSameService(t *testing.T) {
	cat, _ := catalog.New()
	nf, _ := cat.Get("netflix")
	if !sameService(nf, "https://www.netflix.com/watch/1") {
		t.Error("netflix link rejected")
	}
	for _, bad := range []string{"https://www.hulu.com/watch/1", "https://netflix.com.evil.com/", "javascript:alert(1)"} {
		if sameService(nf, bad) {
			t.Errorf("%q accepted as Netflix", bad)
		}
	}
}
