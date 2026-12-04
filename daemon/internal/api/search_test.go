package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"hearth/internal/config"
	"hearth/internal/jellyfin"
	"hearth/internal/tmdb"
)

// A film in your Jellyfin library and on two services: one result, "Your library" first,
// then the service you have the app for.
func TestSearchMergesLibrary(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/Users/u1/Items":
			w.Write([]byte(`{"Items":[{"Id":"jf1","Name":"The Matrix","Type":"Movie","ProductionYear":1999},
				{"Id":"jf2","Name":"The Matrix Resurrections","Type":"Movie","ProductionYear":2021}]}`))
		case "/search/multi":
			w.Write([]byte(`{"results":[{"id":603,"media_type":"movie","title":"The Matrix","release_date":"1999-03-31","poster_path":"/p.jpg"}]}`))
		case "/movie/603/watch/providers":
			w.Write([]byte(`{"results":{"US":{"flatrate":[{"provider_id":8,"provider_name":"Netflix"},{"provider_id":15,"provider_name":"Hulu"}]}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer fake.Close()
	st, _ := config.Open(filepath.Join(t.TempDir(), "s.json"))
	st.Update(func(s *config.Settings) error {
		s.Jellyfin = config.Jellyfin{Server: fake.URL, Token: "t", UserID: "u1"}
		s.TMDBKey, s.Region, s.Installed = "k", "US", []string{"hulu"}
		return nil
	})
	s, _ := testServer(t)
	s.Settings, s.Jellyfin = st, jellyfin.New(st, "test")
	s.TMDB = tmdb.New()
	s.TMDB.Base = fake.URL

	w := httptest.NewRecorder()
	s.search(w, httptest.NewRequest("GET", "/api/search?q=matrix", nil))
	var out []struct {
		Kind, ID, Title, Subtitle string
		Services                  []tmdb.Provider
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err, w.Body.String())
	}
	var titles []string
	for _, r := range out {
		titles = append(titles, r.Kind+":"+r.Title)
	}
	// The library's "The Matrix" is folded into the TMDB result; Resurrections stays.
	if len(out) != 2 || out[0].Title != "The Matrix Resurrections" || out[1].Kind != "title" {
		t.Fatalf("results %v", titles)
	}
	m := out[1]
	if len(m.Services) != 3 || m.Services[0].ItemID != "jf1" || m.Services[1].AppID != "hulu" || m.Services[2].AppID != "netflix" {
		t.Fatalf("services %+v", m.Services)
	}
	if m.Subtitle != "1999 · In your library · Also on Hulu, Netflix" {
		t.Fatalf("subtitle %q", m.Subtitle)
	}
}
