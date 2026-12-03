package jellyfin

import "testing"

func TestParseReply(t *testing.T) {
	s, ok := parseReply([]byte(`{"Address":"http://192.168.1.20:8096/","Id":"abc","Name":"Media","EndpointAddress":null}`))
	if !ok || s.Address != "http://192.168.1.20:8096" || s.Name != "Media" || s.ID != "abc" {
		t.Fatalf("got %+v %v", s, ok)
	}
	if _, ok := parseReply([]byte("not json")); ok {
		t.Fatal("accepted junk")
	}
	if _, ok := parseReply([]byte(`{"Name":"x"}`)); ok {
		t.Fatal("accepted reply without address")
	}
}
