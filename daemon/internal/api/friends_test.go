package api

import "testing"

func TestParseInvite(t *testing.T) {
	for link, want := range map[string][2]string{
		"https://party.example.net/party/j/K74MQ2":      {"https://party.example.net", "K74MQ2"},
		" https://home.example.net/tv/party/j/AB23CD/ ": {"https://home.example.net/tv", "AB23CD"},
		"http://192.168.1.5:7401/party/j/ZZZZZZ":        {"http://192.168.1.5:7401", "ZZZZZZ"},
	} {
		b, c, err := parseInvite(link)
		if err != nil || b != want[0] || c != want[1] {
			t.Errorf("%q → %q %q %v", link, b, c, err)
		}
	}
	for _, bad := range []string{"", "K74MQ2", "ftp://x/party/j/A", "https://x/other/A", "https://x/party/j/"} {
		if _, _, err := parseInvite(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// Only the friends' paths are open without pairing, and they need a valid invite.
func TestFriendPathsNeedInvite(t *testing.T) {
	_, h := testServer(t)
	for _, c := range []struct{ method, path string }{
		{"GET", "/party/f/api/party/feed"}, {"GET", "/party/f/api/party/clock"},
		{"POST", "/party/f/api/party/control"}, {"POST", "/party/f/api/party/switch"},
	} {
		if w := do(h, c.method, c.path, "203.0.113.9:4000", "party.example.net", map[string]string{"Content-Type": "application/json"}); w.Code != 403 {
			t.Errorf("%s %s without an invite: %d", c.method, c.path, w.Code)
		}
	}
	if w := do(h, "POST", "/party/j/NOPE00/join", "203.0.113.9:4000", "party.example.net", map[string]string{"Content-Type": "application/json"}); w.Code != 404 {
		t.Errorf("join with a wrong code: %d", w.Code)
	}
	if w := do(h, "GET", "/api/party", "203.0.113.9:4000", "party.example.net", nil); w.Code != 401 {
		t.Errorf("the rest of the API from outside: %d", w.Code)
	}
}
