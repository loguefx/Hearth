package cast

import (
	"encoding/xml"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type fakeHost struct {
	mu                          sync.Mutex
	state                       string
	pos, dur                    float64
	played, title, art, youtube string
	vol                         int
	allow                       bool
}

func (f *fakeHost) Name() string { return "Living Room" }
func (f *fakeHost) PlayMedia(url, title, art, from string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.played, f.title, f.art, f.state, f.dur = url, title, art, "PLAYING", 600
	return nil
}
func (f *fakeHost) Pause()                     { f.mu.Lock(); f.state = "PAUSED_PLAYBACK"; f.mu.Unlock() }
func (f *fakeHost) Resume()                    { f.mu.Lock(); f.state = "PLAYING"; f.mu.Unlock() }
func (f *fakeHost) Stop()                      { f.mu.Lock(); f.state = "STOPPED"; f.mu.Unlock() }
func (f *fakeHost) Seek(s float64)             { f.mu.Lock(); f.pos = s; f.mu.Unlock() }
func (f *fakeHost) Volume() (int, bool)        { return f.vol, false }
func (f *fakeHost) SetVolume(v int)            { f.vol = v }
func (f *fakeHost) SetMute(bool)               {}
func (f *fakeHost) Allow(ip, who string) bool  { return f.allow }
func (f *fakeHost) OpenYouTube(p string) error { f.youtube = p; return nil }
func (f *fakeHost) YouTubeRunning() bool       { return f.youtube != "" }
func (f *fakeHost) CloseYouTube()              { f.youtube = "" }
func (f *fakeHost) NowInfo() (string, string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.title, "", f.art
}
func (f *fakeHost) Status() (string, float64, float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state == "" {
		return "STOPPED", 0, 0
	}
	return f.state, f.pos, f.dur
}

func setup() (*fakeHost, *httptest.Server) {
	h := &fakeHost{allow: true, vol: 30}
	on := func() bool { return true }
	r := &Receiver{Host: h, Log: slog.Default(), UUID: "11111111-2222-4333-8444-555566667777", Port: "80",
		LocalIP: func() string { return "192.168.1.5" }, DLNA: on, DIAL: on}
	return h, httptest.NewServer(r.Handler())
}

func soapCall(t *testing.T, srv *httptest.Server, svc, action, args string) (int, string) {
	body := `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:` + action +
		` xmlns:u="urn:schemas-upnp-org:service:` + svc + `:1"><InstanceID>0</InstanceID>` + args + `</u:` + action + `></s:Body></s:Envelope>`
	req, _ := http.NewRequest("POST", srv.URL+"/dlna/control/"+svc, strings.NewReader(body))
	req.Header.Set("SOAPACTION", `"urn:schemas-upnp-org:service:`+svc+`:1#`+action+`"`)
	req.Header.Set("User-Agent", "Linux/6 UPnP/1.0 BubbleUPnP/3.7")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestDLNA(t *testing.T) {
	h, srv := setup()
	defer srv.Close()
	meta := `&lt;DIDL-Lite&gt;&lt;item&gt;&lt;dc:title&gt;Holiday &amp;amp; Beach&lt;/dc:title&gt;&lt;upnp:albumArtURI&gt;http://phone/a.jpg&lt;/upnp:albumArtURI&gt;&lt;/item&gt;&lt;/DIDL-Lite&gt;`
	if c, b := soapCall(t, srv, "AVTransport", "SetAVTransportURI", "<CurrentURI>http://192.168.1.9:8080/v.mp4</CurrentURI><CurrentURIMetaData>"+meta+"</CurrentURIMetaData>"); c != 200 {
		t.Fatalf("set uri: %d %s", c, b)
	}
	soapCall(t, srv, "AVTransport", "Play", "<Speed>1</Speed>")
	if h.played != "http://192.168.1.9:8080/v.mp4" || h.title != "Holiday & Beach" || h.art != "http://phone/a.jpg" {
		t.Fatalf("played %+v", h)
	}
	if _, b := soapCall(t, srv, "AVTransport", "GetTransportInfo", ""); !strings.Contains(b, "<CurrentTransportState>PLAYING</CurrentTransportState>") {
		t.Fatal(b)
	}
	soapCall(t, srv, "AVTransport", "Seek", "<Unit>REL_TIME</Unit><Target>0:01:30</Target>")
	if _, b := soapCall(t, srv, "AVTransport", "GetPositionInfo", ""); !strings.Contains(b, "<RelTime>0:01:30</RelTime>") || !strings.Contains(b, "<TrackDuration>0:10:00</TrackDuration>") {
		t.Fatal(b)
	}
	soapCall(t, srv, "AVTransport", "Pause", "")
	soapCall(t, srv, "AVTransport", "Play", "<Speed>1</Speed>")
	if h.state != "PLAYING" {
		t.Fatal("resume after pause")
	}
	soapCall(t, srv, "AVTransport", "Stop", "")
	soapCall(t, srv, "RenderingControl", "SetVolume", "<Channel>Master</Channel><DesiredVolume>55</DesiredVolume>")
	if _, b := soapCall(t, srv, "RenderingControl", "GetVolume", "<Channel>Master</Channel>"); !strings.Contains(b, "<CurrentVolume>55</CurrentVolume>") {
		t.Fatal(b)
	}
	if c, b := soapCall(t, srv, "AVTransport", "SetAVTransportURI", "<CurrentURI>file:///etc/passwd</CurrentURI>"); c != 500 || !strings.Contains(b, "<errorCode>714</errorCode>") {
		t.Fatalf("file uri accepted: %d %s", c, b)
	}
	h.allow = false
	if c, b := soapCall(t, srv, "AVTransport", "SetAVTransportURI", "<CurrentURI>http://x/y.mp4</CurrentURI>"); c != 500 || !strings.Contains(b, "606") {
		t.Fatalf("blocked guest: %d %s", c, b)
	}
	// Descriptions are well-formed XML.
	for _, p := range []string{"desc.xml", "AVTransport.xml", "RenderingControl.xml", "ConnectionManager.xml"} {
		resp, _ := http.Get(srv.URL + "/dlna/" + p)
		b, _ := io.ReadAll(resp.Body)
		var v any
		if err := xml.Unmarshal(b, &v); err != nil || resp.StatusCode != 200 {
			t.Fatalf("%s: %d %v", p, resp.StatusCode, err)
		}
	}
}

func TestDIAL(t *testing.T) {
	h, srv := setup()
	defer srv.Close()
	resp, _ := http.Get(srv.URL + "/dial/desc.xml")
	if resp.Header.Get("Application-URL") != "http://192.168.1.5:80/dial/apps/" {
		t.Fatal(resp.Header)
	}
	resp, _ = http.Post(srv.URL+"/dial/apps/YouTube", "text/plain", strings.NewReader("pairingCode=abc-123&theme=cl&v=dQw4w9WgXcQ"))
	if resp.StatusCode != 201 || !strings.HasSuffix(resp.Header.Get("Location"), "/dial/apps/YouTube/run") || !strings.Contains(h.youtube, "pairingCode=abc-123") {
		t.Fatalf("launch: %d %q", resp.StatusCode, h.youtube)
	}
	resp, _ = http.Get(srv.URL + "/dial/apps/YouTube")
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), "<state>running</state>") {
		t.Fatal(string(b))
	}
	req, _ := http.NewRequest("DELETE", srv.URL+"/dial/apps/YouTube/run", nil)
	http.DefaultClient.Do(req)
	if h.youtube != "" {
		t.Fatal("not stopped")
	}
	req, _ = http.NewRequest("POST", srv.URL+"/dial/apps/YouTube", strings.NewReader("pairingCode=x"))
	req.Header.Set("Origin", "https://evil.example")
	if resp, _ := http.DefaultClient.Do(req); resp.StatusCode != 403 {
		t.Fatal("web page allowed to launch")
	}
}

func TestOnlyHomeNetwork(t *testing.T) {
	if _, ok := lan(&http.Request{RemoteAddr: "8.8.8.8:5000"}); ok {
		t.Fatal("internet address allowed")
	}
	if _, ok := lan(&http.Request{RemoteAddr: "192.168.0.20:5000"}); !ok {
		t.Fatal("home address refused")
	}
}
