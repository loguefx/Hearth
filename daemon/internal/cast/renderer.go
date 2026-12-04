package cast

// DLNA / UPnP MediaRenderer: phones and PCs "push" a video, song or photo URL and control
// playback (BubbleUPnP, Windows "Cast to device", many gallery and file apps).

import (
	"context"
	"encoding/xml"
	"fmt"
	"hearth/internal/peers"
	"html"
	"io"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Host is what the receivers need from Hearth.
type Host interface {
	Name() string
	// PlayMedia plays a URL in the native player (video, audio or a picture).
	PlayMedia(url, title, artwork, from string) error
	Pause()
	Resume()
	Stop()
	Seek(seconds float64)
	// Status of the player: "PLAYING" | "PAUSED_PLAYBACK" | "STOPPED".
	Status() (state string, pos, dur float64)
	Volume() (level int, muted bool)
	SetVolume(level int)
	SetMute(muted bool)
	// Allow asks whether a device that isn't paired may cast (the Guests setting; "ask" puts
	// a question on the TV and waits for the answer).
	Allow(ip, who string) bool
	// OpenYouTube starts YouTube's TV interface with the phone's pairing parameters.
	OpenYouTube(params string) error
	YouTubeRunning() bool
	CloseYouTube()
}

// Receiver serves DLNA and DIAL and advertises them.
type Receiver struct {
	Host    Host
	Log     *slog.Logger
	UUID    string // stable id of this TV
	Port    string
	LocalIP func() string
	DLNA    func() bool // switched on in Settings
	DIAL    func() bool

	mu       sync.Mutex
	uri      string // AVTransport's current URI
	meta     string // its DIDL-Lite metadata (echoed back)
	title    string
	artwork  string
	playedAt string // the URI the player was started with
}

func (r *Receiver) dialUUID() string { return r.UUID[:len(r.UUID)-4] + "d1a1" }

// Run advertises the receivers on the network until ctx ends.
func (r *Receiver) Run(ctx context.Context) {
	s := &SSDP{Log: r.Log, Port: r.Port, LocalIP: r.LocalIP}
	s.device(r.UUID, "/dlna/desc.xml", r.DLNA,
		"urn:schemas-upnp-org:device:MediaRenderer:1",
		"urn:schemas-upnp-org:service:AVTransport:1",
		"urn:schemas-upnp-org:service:RenderingControl:1",
		"urn:schemas-upnp-org:service:ConnectionManager:1")
	s.device(r.dialUUID(), "/dial/desc.xml", r.DIAL,
		"urn:dial-multiscreen-org:device:dial:1",
		"urn:dial-multiscreen-org:service:dial:1")
	// Other Hearth TVs in the house find this one (to link up, share profiles, move playback).
	s.device(r.UUID[:len(r.UUID)-4]+"4ea7", peers.HelloPath, func() bool { return true }, peers.SearchTarget)
	s.Run(ctx)
}

// lan: only devices on the home network (and this box) may use the receivers.
func lan(req *http.Request) (string, bool) {
	host, _, err := net.SplitHostPort(req.RemoteAddr)
	if err != nil {
		return "", false
	}
	ip := net.ParseIP(host)
	return host, ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast())
}

// Handler serves /dlna/… and /dial/….
func (r *Receiver) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/dlna/", r.dlna)
	mux.HandleFunc("/dial/", r.dial)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if _, ok := lan(req); !ok {
			http.Error(w, "not on this network", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, req)
	})
}

func (r *Receiver) dlna(w http.ResponseWriter, req *http.Request) {
	if !r.DLNA() {
		http.NotFound(w, req)
		return
	}
	switch p := strings.TrimPrefix(req.URL.Path, "/dlna/"); {
	case p == "desc.xml":
		writeXML(w, fmt.Sprintf(rendererDesc, html.EscapeString(r.Host.Name()), r.UUID))
	case strings.HasSuffix(p, ".xml"):
		if scpd, ok := scpds[strings.TrimSuffix(p, ".xml")]; ok {
			writeXML(w, scpd)
		} else {
			http.NotFound(w, req)
		}
	case strings.HasPrefix(p, "control/"):
		r.soap(w, req, strings.TrimPrefix(p, "control/"))
	case strings.HasPrefix(p, "event/"):
		// Control points subscribe for change events; they also poll, which is all we need.
		switch req.Method {
		case "SUBSCRIBE":
			sid := req.Header.Get("Sid")
			if sid == "" {
				sid = "uuid:" + newUUID()
			}
			w.Header().Set("SID", sid)
			w.Header().Set("TIMEOUT", "Second-1800")
		case "UNSUBSCRIBE":
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	default:
		http.NotFound(w, req)
	}
}

func writeXML(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", `text/xml; charset="utf-8"`)
	_, _ = io.WriteString(w, body)
}

// soapArgs reads the action's arguments from a SOAP body.
func soapArgs(body io.Reader, action string) map[string]string {
	args := map[string]string{}
	d := xml.NewDecoder(io.LimitReader(body, 64<<10))
	in, cur := false, ""
	for {
		tok, err := d.Token()
		if err != nil {
			return args
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == action {
				in = true
			} else if in {
				cur = t.Name.Local
			}
		case xml.CharData:
			if in && cur != "" {
				args[cur] += string(t)
			}
		case xml.EndElement:
			if t.Name.Local == action {
				return args
			}
			cur = ""
		}
	}
}

func hms(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	s := int(sec + 0.5)
	return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
}

func parseHMS(v string) (float64, bool) {
	parts := strings.Split(strings.TrimSpace(v), ":")
	if len(parts) != 3 {
		return 0, false
	}
	h, e1 := strconv.Atoi(parts[0])
	m, e2 := strconv.Atoi(parts[1])
	s, e3 := strconv.ParseFloat(parts[2], 64)
	if e1 != nil || e2 != nil || e3 != nil {
		return 0, false
	}
	return float64(h*3600+m*60) + s, true
}

var (
	didlTitle = regexp.MustCompile(`(?s)<dc:title[^>]*>(.*?)</dc:title>`)
	didlArt   = regexp.MustCompile(`(?s)<upnp:albumArtURI[^>]*>(.*?)</upnp:albumArtURI>`)
)

func didlField(re *regexp.Regexp, meta string) string {
	if m := re.FindStringSubmatch(meta); m != nil {
		return strings.TrimSpace(html.UnescapeString(m[1]))
	}
	return ""
}

// who names the sender for the TV ("BubbleUPnP", else its address).
func who(req *http.Request, ip string) string {
	ua := req.Header.Get("User-Agent")
	for _, f := range strings.Fields(ua) {
		name := strings.SplitN(f, "/", 2)[0]
		if name != "" && !strings.EqualFold(name, "UPnP") && !strings.EqualFold(name, "DLNADOC") && !strings.EqualFold(name, "Linux") &&
			!strings.EqualFold(name, "Android") && !strings.HasPrefix(name, "(") && len(name) > 2 {
			return name
		}
	}
	return ip
}

func (r *Receiver) soap(w http.ResponseWriter, req *http.Request, svc string) {
	sa := strings.Trim(req.Header.Get("Soapaction"), `"`)
	i := strings.LastIndex(sa, "#")
	if req.Method != http.MethodPost || i < 0 {
		http.Error(w, "bad SOAP request", http.StatusBadRequest)
		return
	}
	ns, action := sa[:i], sa[i+1:]
	args := soapArgs(req.Body, action)
	ip, _ := lan(req)
	out, code := r.do(svc, action, args, req, ip)
	if code != 0 {
		w.WriteHeader(http.StatusInternalServerError)
		writeXML(w, fmt.Sprintf(soapFault, code, faults[code]))
		return
	}
	var b strings.Builder
	for _, kv := range out {
		fmt.Fprintf(&b, "<%s>%s</%s>", kv[0], html.EscapeString(kv[1]), kv[0])
	}
	writeXML(w, fmt.Sprintf(soapResponse, action, ns, b.String(), action))
}

var faults = map[int]string{401: "Invalid Action", 402: "Invalid Args", 701: "Transition not available", 714: "Illegal MIME-type", 606: "Action not authorized"}

// do runs one action and returns its output arguments (in order) or a UPnP error code.
func (r *Receiver) do(svc, action string, a map[string]string, req *http.Request, ip string) ([][2]string, int) {
	h := r.Host
	switch svc + "#" + action {
	case "AVTransport#SetAVTransportURI":
		uri := strings.TrimSpace(a["CurrentURI"])
		if !strings.HasPrefix(uri, "http://") && !strings.HasPrefix(uri, "https://") {
			return nil, 714
		}
		if !h.Allow(ip, who(req, ip)) {
			return nil, 606
		}
		meta := a["CurrentURIMetaData"]
		r.mu.Lock()
		r.uri, r.meta = uri, meta
		r.title, r.artwork = didlField(didlTitle, meta), didlField(didlArt, meta)
		r.mu.Unlock()
		// Most control points send Play next; a few expect playback to start right away.
		go func() {
			time.Sleep(1500 * time.Millisecond)
			if st, _, _ := h.Status(); st == "STOPPED" {
				r.mu.Lock()
				pending := r.uri == uri && r.playedAt != uri
				r.mu.Unlock()
				if pending {
					r.start(uri, who(req, ip))
				}
			}
		}()
		return nil, 0
	case "AVTransport#Play":
		r.mu.Lock()
		uri, played := r.uri, r.playedAt
		r.mu.Unlock()
		st, _, _ := h.Status()
		switch {
		case uri == "":
			return nil, 701
		case st == "PAUSED_PLAYBACK" && played == uri:
			h.Resume()
		case st == "STOPPED" || played != uri:
			if !h.Allow(ip, who(req, ip)) {
				return nil, 606
			}
			if err := r.start(uri, who(req, ip)); err != nil {
				r.Log.Warn("cast play failed", "err", err)
				return nil, 701
			}
		}
		return nil, 0
	case "AVTransport#Pause":
		h.Pause()
		return nil, 0
	case "AVTransport#Stop":
		h.Stop()
		r.mu.Lock()
		r.playedAt = ""
		r.mu.Unlock()
		return nil, 0
	case "AVTransport#Seek":
		if a["Unit"] != "REL_TIME" && a["Unit"] != "ABS_TIME" {
			return nil, 402
		}
		sec, ok := parseHMS(a["Target"])
		if !ok {
			return nil, 402
		}
		h.Seek(sec)
		return nil, 0
	case "AVTransport#GetTransportInfo":
		st, _, _ := h.Status()
		return [][2]string{{"CurrentTransportState", st}, {"CurrentTransportStatus", "OK"}, {"CurrentSpeed", "1"}}, 0
	case "AVTransport#GetPositionInfo":
		_, pos, dur := h.Status()
		r.mu.Lock()
		uri, meta := r.uri, r.meta
		r.mu.Unlock()
		return [][2]string{{"Track", "1"}, {"TrackDuration", hms(dur)}, {"TrackMetaData", meta}, {"TrackURI", uri},
			{"RelTime", hms(pos)}, {"AbsTime", hms(pos)}, {"RelCount", "2147483647"}, {"AbsCount", "2147483647"}}, 0
	case "AVTransport#GetMediaInfo":
		_, _, dur := h.Status()
		r.mu.Lock()
		uri, meta := r.uri, r.meta
		r.mu.Unlock()
		return [][2]string{{"NrTracks", "1"}, {"MediaDuration", hms(dur)}, {"CurrentURI", uri}, {"CurrentURIMetaData", meta},
			{"NextURI", ""}, {"NextURIMetaData", ""}, {"PlayMedium", "NETWORK"}, {"RecordMedium", "NOT_IMPLEMENTED"}, {"WriteStatus", "NOT_IMPLEMENTED"}}, 0
	case "AVTransport#GetTransportSettings":
		return [][2]string{{"PlayMode", "NORMAL"}, {"RecQualityMode", "NOT_IMPLEMENTED"}}, 0
	case "AVTransport#GetDeviceCapabilities":
		return [][2]string{{"PlayMedia", "NETWORK"}, {"RecMedia", "NOT_IMPLEMENTED"}, {"RecQualityModes", "NOT_IMPLEMENTED"}}, 0
	case "AVTransport#GetCurrentTransportActions":
		return [][2]string{{"Actions", "Play,Pause,Stop,Seek"}}, 0
	case "RenderingControl#GetVolume":
		v, _ := h.Volume()
		return [][2]string{{"CurrentVolume", strconv.Itoa(v)}}, 0
	case "RenderingControl#SetVolume":
		v, err := strconv.Atoi(a["DesiredVolume"])
		if err != nil {
			return nil, 402
		}
		h.SetVolume(max(0, min(100, v)))
		return nil, 0
	case "RenderingControl#GetMute":
		_, m := h.Volume()
		return [][2]string{{"CurrentMute", map[bool]string{true: "1", false: "0"}[m]}}, 0
	case "RenderingControl#SetMute":
		h.SetMute(a["DesiredMute"] == "1" || strings.EqualFold(a["DesiredMute"], "true"))
		return nil, 0
	case "ConnectionManager#GetProtocolInfo":
		return [][2]string{{"Source", ""}, {"Sink", sinkProtocols}}, 0
	case "ConnectionManager#GetCurrentConnectionIDs":
		return [][2]string{{"ConnectionIDs", "0"}}, 0
	case "ConnectionManager#GetCurrentConnectionInfo":
		return [][2]string{{"RcsID", "0"}, {"AVTransportID", "0"}, {"ProtocolInfo", ""}, {"PeerConnectionManager", ""},
			{"PeerConnectionID", "-1"}, {"Direction", "Input"}, {"Status", "OK"}}, 0
	}
	return nil, 401
}

func (r *Receiver) start(uri, from string) error {
	r.mu.Lock()
	title, art := r.title, r.artwork
	r.playedAt = uri
	r.mu.Unlock()
	return r.Host.PlayMedia(uri, title, art, from)
}

var sinkProtocols = strings.Join([]string{
	"http-get:*:video/mp4:*", "http-get:*:video/x-matroska:*", "http-get:*:video/webm:*", "http-get:*:video/mpeg:*",
	"http-get:*:video/quicktime:*", "http-get:*:video/x-msvideo:*", "http-get:*:video/mp2t:*", "http-get:*:application/vnd.apple.mpegurl:*",
	"http-get:*:application/x-mpegURL:*", "http-get:*:audio/mpeg:*", "http-get:*:audio/mp4:*", "http-get:*:audio/flac:*",
	"http-get:*:audio/x-flac:*", "http-get:*:audio/ogg:*", "http-get:*:audio/wav:*", "http-get:*:audio/aac:*",
	"http-get:*:image/jpeg:*", "http-get:*:image/png:*", "http-get:*:image/gif:*", "http-get:*:image/webp:*",
	"http-get:*:video/*:*", "http-get:*:audio/*:*", "http-get:*:image/*:*",
}, ",")

const soapResponse = `<?xml version="1.0" encoding="utf-8"?>
<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:%sResponse xmlns:u="%s">%s</u:%sResponse></s:Body></s:Envelope>`

const soapFault = `<?xml version="1.0" encoding="utf-8"?>
<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><s:Fault><faultcode>s:Client</faultcode><faultstring>UPnPError</faultstring><detail><UPnPError xmlns="urn:schemas-upnp-org:control-1-0"><errorCode>%d</errorCode><errorDescription>%s</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>`

const rendererDesc = `<?xml version="1.0" encoding="utf-8"?>
<root xmlns="urn:schemas-upnp-org:device-1-0" xmlns:dlna="urn:schemas-dlna-org:device-1-0">
<specVersion><major>1</major><minor>0</minor></specVersion>
<device>
<deviceType>urn:schemas-upnp-org:device:MediaRenderer:1</deviceType>
<friendlyName>%s</friendlyName>
<manufacturer>Hearth</manufacturer><modelName>Hearth TV</modelName><modelNumber>1</modelNumber>
<dlna:X_DLNADOC>DMR-1.50</dlna:X_DLNADOC>
<UDN>uuid:%s</UDN>
<serviceList>
<service><serviceType>urn:schemas-upnp-org:service:AVTransport:1</serviceType><serviceId>urn:upnp-org:serviceId:AVTransport</serviceId><SCPDURL>/dlna/AVTransport.xml</SCPDURL><controlURL>/dlna/control/AVTransport</controlURL><eventSubURL>/dlna/event/AVTransport</eventSubURL></service>
<service><serviceType>urn:schemas-upnp-org:service:RenderingControl:1</serviceType><serviceId>urn:upnp-org:serviceId:RenderingControl</serviceId><SCPDURL>/dlna/RenderingControl.xml</SCPDURL><controlURL>/dlna/control/RenderingControl</controlURL><eventSubURL>/dlna/event/RenderingControl</eventSubURL></service>
<service><serviceType>urn:schemas-upnp-org:service:ConnectionManager:1</serviceType><serviceId>urn:upnp-org:serviceId:ConnectionManager</serviceId><SCPDURL>/dlna/ConnectionManager.xml</SCPDURL><controlURL>/dlna/control/ConnectionManager</controlURL><eventSubURL>/dlna/event/ConnectionManager</eventSubURL></service>
</serviceList>
</device>
</root>`
