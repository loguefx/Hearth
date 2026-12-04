package tmdb

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearch(t *testing.T) {
	var auth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = append(auth, r.URL.Query().Get("api_key")+"|"+r.Header.Get("Authorization"))
		switch {
		case r.URL.Path == "/search/multi":
			w.Write([]byte(`{"results":[
				{"id":1,"media_type":"tv","name":"Severance","first_air_date":"2022-02-17","poster_path":"/s.jpg"},
				{"id":2,"media_type":"person","name":"Adam Scott","poster_path":"/p.jpg"},
				{"id":3,"media_type":"movie","title":"No Poster","release_date":"2020-01-01"}]}`))
		case r.URL.Path == "/tv/1/watch/providers":
			w.Write([]byte(`{"results":{"US":{"flatrate":[{"provider_id":350,"provider_name":"Apple TV+"},{"provider_id":99,"provider_name":"Odd Service"}],"ads":[{"provider_id":350,"provider_name":"Apple TV+"}]}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := New()
	c.Base = srv.URL
	got, err := c.Search(context.Background(), "abc123", "severance", "us", "en-US")
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %+v", err, got)
	}
	s := got[0]
	if s.Name != "Severance" || s.Year != "2022" || !strings.HasSuffix(s.Poster, "/w342/s.jpg") {
		t.Fatalf("%+v", s)
	}
	if len(s.Services) != 2 || s.Services[0].AppID != "apple-tv" || s.Services[1].AppID != "" || s.Services[1].Name != "Odd Service" {
		t.Fatalf("services %+v", s.Services)
	}
	if auth[0] != "abc123|" {
		t.Fatalf("v3 key should go in the URL: %v", auth)
	}
	// Cached: no second request.
	n := len(auth)
	c.Search(context.Background(), "abc123", "Severance", "US", "en-US")
	if len(auth) != n {
		t.Fatal("not cached")
	}
	// v4 tokens go in the header.
	c.Search(context.Background(), "eyJhbGciOi.x.y", "other", "US", "en-US")
	if !strings.HasPrefix(auth[n], "|Bearer eyJ") {
		t.Fatalf("v4 token: %v", auth[n:])
	}
	if SearchURL("netflix", "Stranger Things") != "https://www.netflix.com/search?q=Stranger+Things" {
		t.Fatal(SearchURL("netflix", "Stranger Things"))
	}
}
