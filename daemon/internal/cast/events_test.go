package cast

import (
	"context"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEvents(t *testing.T) {
	h := &fakeHost{allow: true, vol: 30}
	on := func() bool { return true }
	r := &Receiver{Host: h, Log: slog.Default(), UUID: "11111111-2222-4333-8444-555566667777", Port: "80",
		LocalIP: func() string { return "127.0.0.1" }, DLNA: on, DIAL: on}
	srv := httptest.NewServer(r.Handler())
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.watchEvents(ctx)

	got := make(chan [2]string, 10) // SEQ, LastChange
	cb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		lc := html.UnescapeString(string(b))
		if req.Method == "NOTIFY" && req.Header.Get("NTS") == "upnp:propchange" {
			got <- [2]string{req.Header.Get("SEQ"), lc}
		}
	}))
	defer cb.Close()

	sub := func(callback string) *http.Response {
		req, _ := http.NewRequest("SUBSCRIBE", srv.URL+"/dlna/event/AVTransport", nil)
		req.Header.Set("CALLBACK", "<"+callback+">")
		req.Header.Set("NT", "upnp:event")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	if resp := sub("http://192.0.2.9/elsewhere"); resp.StatusCode != http.StatusPreconditionFailed {
		t.Fatal("callback to another device accepted", resp.StatusCode)
	}
	resp := sub(cb.URL + "/notify")
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("SID"), "uuid:") {
		t.Fatal(resp.Status, resp.Header)
	}
	wait := func(what string) [2]string {
		select {
		case e := <-got:
			return e
		case <-time.After(3 * time.Second):
			t.Fatal("no event:", what)
		}
		return [2]string{}
	}
	first := wait("initial")
	if first[0] != "0" || !strings.Contains(first[1], `TransportState val="STOPPED"`) {
		t.Fatal(first)
	}
	// Something starts playing (not cast): the event says so, with its title.
	h.PlayMedia("http://jf/stream", "S01E02 · Pilot", "https://img/x.jpg", "")
	e := wait("playing")
	for e[0] == "1" && !strings.Contains(e[1], "PLAYING") {
		e = wait("playing")
	}
	if !strings.Contains(e[1], `TransportState val="PLAYING"`) || !strings.Contains(e[1], "S01E02 · Pilot") || !strings.Contains(e[1], "https://img/x.jpg") {
		t.Fatal(e)
	}
	// Nothing changes: no more events.
	select {
	case e := <-got:
		t.Fatal("unchanged state sent again", e)
	case <-time.After(1500 * time.Millisecond):
	}
	// Renewal keeps the same SID.
	req, _ := http.NewRequest("SUBSCRIBE", srv.URL+"/dlna/event/AVTransport", nil)
	req.Header.Set("SID", resp.Header.Get("SID"))
	if r2, _ := http.DefaultClient.Do(req); r2.StatusCode != 200 || r2.Header.Get("SID") != resp.Header.Get("SID") {
		t.Fatal("renewal")
	}
}
