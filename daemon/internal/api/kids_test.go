package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hearth/internal/profiles"
)

func post(h http.HandlerFunc, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/x", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	h(w, r)
	return w
}

func TestKidsRules(t *testing.T) {
	s, _ := testServer(t)
	s.Profiles = profiles.Open(t.TempDir())
	kid, _ := s.Profiles.Add("Mia", "")
	_ = s.Profiles.SetRules(kid.ID, profiles.Rules{Kids: true, Apps: []string{"youtube"}, MaxAge: 9, DailyMinutes: 1})
	s.Profiles.SetCurrent(kid.ID)

	// No PIN set yet: nothing is locked.
	gate := s.parentGate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ok(w) }))
	try := func(path string) int {
		w := httptest.NewRecorder()
		gate.ServeHTTP(w, httptest.NewRequest("POST", path, nil))
		return w.Code
	}
	if try("/api/settings") != 200 {
		t.Fatal("no PIN: open")
	}
	_ = s.Profiles.SetPIN("2468")
	if try("/api/settings") != 403 || try("/api/apps/install") != 403 || try("/api/input") != 200 {
		t.Fatal("gate")
	}

	// Leaving the kids profile needs the PIN; wrong ones are refused, then slowed down.
	if w := post(s.profileSwitch, `{"id":"default"}`); w.Code != 403 || !strings.Contains(w.Body.String(), `"pin":true`) {
		t.Fatal("switch without PIN", w.Code, w.Body)
	}
	for i := 0; i < 5; i++ {
		post(s.profileSwitch, `{"id":"default","pin":"0000"}`)
	}
	if w := post(s.parentUnlock, `{"pin":"2468"}`); w.Code != 403 || !strings.Contains(w.Body.String(), "Too many") {
		t.Fatal("lockout", w.Body)
	}
	s.par.wrong = 0
	if w := post(s.parentUnlock, `{"pin":"2468"}`); w.Code != 200 || try("/api/settings") != 200 {
		t.Fatal("unlock", w.Body)
	}

	// Apps, ratings and time.
	if s.appAllowed("youtube", "YouTube") != nil || s.appAllowed("netflix", "Netflix") == nil {
		t.Fatal("apps")
	}
	if s.ratingAllowed("TV-Y7") != nil || s.ratingAllowed("PG-13") == nil || s.ratingAllowed("") != nil {
		t.Fatal("ratings")
	}
	if s.MayWatch() != nil {
		t.Fatal("time left")
	}
	s.Profiles.AddMinute(kid.ID)
	if s.MayWatch() != errTimesUp || s.appAllowed("youtube", "YouTube") != errTimesUp {
		t.Fatal("times up")
	}
}
