package api

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hearth/internal/config"
	"hearth/internal/jellyfin"
	"hearth/internal/party"
)

// The host serves a Jellyfin video to the party's TVs: seeking works (ranges), the
// Jellyfin key stays on the host, and the TV's own cookies don't go to Jellyfin.
func TestPartyStreamJellyfin(t *testing.T) {
	video := bytes.Repeat([]byte("0123456789"), 10000)
	var gotKey, gotCookie string
	jf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/Videos/item1/stream" {
			http.NotFound(w, r)
			return
		}
		gotKey, gotCookie = r.URL.Query().Get("api_key"), r.Header.Get("Cookie")
		http.ServeContent(w, r, "v.mkv", time.Time{}, bytes.NewReader(video))
	}))
	defer jf.Close()

	st, err := config.Open(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = st.Update(func(s *config.Settings) error {
		s.Jellyfin = config.Jellyfin{Server: jf.URL, Token: "SECRET"}
		return nil
	})
	s, h := testServer(t)
	s.Settings, s.Jellyfin = st, jellyfin.New(st, "test")
	s.pt.host = &hostParty{key: "k3y", src: partySource{Kind: "jellyfin", ID: "item1"}, view: party.View{ID: "p"}}

	get := func(path string, hdr map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = "192.168.1.30:4000" // another TV on the network
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := get("/party/stream/wrong", nil); w.Code != http.StatusNotFound {
		t.Fatalf("wrong key: %d", w.Code)
	}
	w := get("/party/stream/k3y", map[string]string{"Range": "bytes=1000-1009", "Cookie": "sb_token=phone"})
	body, _ := io.ReadAll(w.Body)
	if w.Code != http.StatusPartialContent || string(body) != "0123456789" {
		t.Fatalf("range: %d %q", w.Code, body)
	}
	if gotKey != "SECRET" || gotCookie != "" {
		t.Fatalf("to Jellyfin: key %q cookie %q", gotKey, gotCookie)
	}
	if strings.Contains(w.Header().Get("Location")+w.Header().Get("Content-Location"), "SECRET") {
		t.Fatal("the Jellyfin key leaked")
	}
	s.pt.host = nil
	if w := get("/party/stream/k3y", nil); w.Code != http.StatusNotFound {
		t.Fatalf("after the party: %d", w.Code)
	}
}
