package cast

// UPnP eventing for the renderer: control points (Home Assistant's DLNA integration, BubbleUPnP
// and others) subscribe and are told when play state, what's playing, or volume changes,
// for anything Hearth plays (not only what they cast).

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type subscription struct {
	svc      string // AVTransport | RenderingControl | ConnectionManager
	callback []string
	seq      uint32
	expires  time.Time
}

type eventState struct {
	mu   sync.Mutex
	subs map[string]*subscription
	last map[string]string // service → its last LastChange (to send only changes)
}

const subTimeout = 30 * time.Minute

// subscribe handles SUBSCRIBE (new or renewal) and UNSUBSCRIBE for svc.
func (r *Receiver) subscribe(w http.ResponseWriter, req *http.Request, svc, ip string) {
	r.ev.mu.Lock()
	if r.ev.subs == nil {
		r.ev.subs, r.ev.last = map[string]*subscription{}, map[string]string{}
	}
	sid := req.Header.Get("Sid")
	switch req.Method {
	case "UNSUBSCRIBE":
		delete(r.ev.subs, sid)
		r.ev.mu.Unlock()
		return
	case "SUBSCRIBE":
	default:
		r.ev.mu.Unlock()
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if sid != "" { // renewal
		s := r.ev.subs[sid]
		if s == nil {
			r.ev.mu.Unlock()
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		s.expires = time.Now().Add(subTimeout)
		r.ev.mu.Unlock()
		w.Header().Set("SID", sid)
		w.Header().Set("TIMEOUT", "Second-1800")
		return
	}
	// CALLBACK: <http://192.168.1.20:8123/notify>, only to the device that asked (so the TV
	// can't be used to send requests anywhere else).
	var cbs []string
	for _, part := range strings.Split(req.Header.Get("Callback"), ">") {
		u := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(part), "<"))
		if p, err := url.Parse(u); err == nil && p.Scheme == "http" && sameHost(p.Hostname(), ip) {
			cbs = append(cbs, u)
		}
	}
	if len(cbs) == 0 || req.Header.Get("Nt") != "upnp:event" {
		r.ev.mu.Unlock()
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	sid = "uuid:" + newUUID()
	s := &subscription{svc: svc, callback: cbs, expires: time.Now().Add(subTimeout)}
	r.ev.subs[sid] = s
	r.ev.mu.Unlock()
	w.Header().Set("SID", sid)
	w.Header().Set("TIMEOUT", "Second-1800")
	w.WriteHeader(http.StatusOK)
	// The first event (everything, SEQ 0) follows the answer.
	go func() {
		time.Sleep(200 * time.Millisecond)
		r.notify(sid, s, r.lastChange(svc))
	}()
}

func sameHost(host, ip string) bool {
	if host == ip {
		return true
	}
	a, b := net.ParseIP(host), net.ParseIP(ip)
	return a != nil && b != nil && a.Equal(b)
}

// lastChange describes the service's whole state, as UPnP's LastChange event.
func (r *Receiver) lastChange(svc string) string {
	h := r.Host
	var b strings.Builder
	val := func(name, v string) { fmt.Fprintf(&b, `<%s val="%s"/>`, name, html.EscapeString(v)) }
	switch svc {
	case "AVTransport":
		st, _, dur := h.Status()
		meta, uri := r.currentMeta()
		b.WriteString(`<Event xmlns="urn:schemas-upnp-org:metadata-1-0/AVT/"><InstanceID val="0">`)
		val("TransportState", st)
		val("TransportStatus", "OK")
		val("CurrentPlayMode", "NORMAL")
		val("NumberOfTracks", map[bool]string{true: "0", false: "1"}[st == "STOPPED"])
		val("CurrentTrack", map[bool]string{true: "0", false: "1"}[st == "STOPPED"])
		val("CurrentTrackDuration", hms(dur))
		val("CurrentMediaDuration", hms(dur))
		val("CurrentTrackMetaData", meta)
		val("AVTransportURIMetaData", meta)
		val("CurrentTrackURI", uri)
		val("AVTransportURI", uri)
		val("CurrentTransportActions", map[bool]string{true: "Play", false: "Play,Pause,Stop,Seek"}[st == "STOPPED"])
		b.WriteString(`</InstanceID></Event>`)
	case "RenderingControl":
		v, m := h.Volume()
		b.WriteString(`<Event xmlns="urn:schemas-upnp-org:metadata-1-0/RCS/"><InstanceID val="0">`)
		fmt.Fprintf(&b, `<Volume channel="Master" val="%d"/><Mute channel="Master" val="%s"/>`, v, map[bool]string{true: "1", false: "0"}[m])
		b.WriteString(`</InstanceID></Event>`)
	default:
		return ""
	}
	return b.String()
}

// currentMeta is DIDL-Lite for what plays now: the caster's own metadata for something cast
// over DLNA, otherwise what Hearth is playing (a Jellyfin episode, a channel, Spotify...).
func (r *Receiver) currentMeta() (meta, uri string) {
	st, _, _ := r.Host.Status()
	if st == "STOPPED" {
		return "", ""
	}
	r.mu.Lock()
	meta, uri, played := r.meta, r.uri, r.playedAt
	r.mu.Unlock()
	title, artist, art := r.Host.NowInfo()
	if played != "" && played == uri && meta != "" && (title == "" || title == r.title) {
		return meta, uri
	}
	return didl(title, artist, art), ""
}

func didl(title, artist, art string) string {
	if title == "" {
		return ""
	}
	e := html.EscapeString
	s := `<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/">` +
		`<item id="hearth" parentID="0" restricted="1"><dc:title>` + e(title) + `</dc:title>`
	if artist != "" {
		s += `<upnp:artist>` + e(artist) + `</upnp:artist><dc:creator>` + e(artist) + `</dc:creator>`
	}
	if art != "" {
		s += `<upnp:albumArtURI>` + e(art) + `</upnp:albumArtURI>`
	}
	return s + `<upnp:class>object.item.videoItem</upnp:class></item></DIDL-Lite>`
}

func (r *Receiver) notify(sid string, s *subscription, change string) {
	if change == "" {
		return
	}
	body := `<?xml version="1.0" encoding="utf-8"?><e:propertyset xmlns:e="urn:schemas-upnp-org:event-1-0"><e:property><LastChange>` +
		html.EscapeString(change) + `</LastChange></e:property></e:propertyset>`
	r.ev.mu.Lock()
	seq := s.seq
	s.seq++
	cbs := s.callback
	r.ev.mu.Unlock()
	for _, cb := range cbs {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		req, _ := http.NewRequestWithContext(ctx, "NOTIFY", cb, bytes.NewReader([]byte(body)))
		req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
		req.Header.Set("NT", "upnp:event")
		req.Header.Set("NTS", "upnp:propchange")
		req.Header.Set("SID", sid)
		req.Header.Set("SEQ", strconv.FormatUint(uint64(seq), 10))
		resp, err := http.DefaultClient.Do(req)
		cancel()
		if err == nil {
			resp.Body.Close()
			return
		}
	}
}

// watchEvents sends changes to subscribers (checked every second), and drops expired ones.
func (r *Receiver) watchEvents(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		r.ev.mu.Lock()
		if len(r.ev.subs) == 0 {
			r.ev.mu.Unlock()
			continue
		}
		now := time.Now()
		svcs := map[string]bool{}
		for sid, s := range r.ev.subs {
			if now.After(s.expires) {
				delete(r.ev.subs, sid)
				continue
			}
			svcs[s.svc] = true
		}
		r.ev.mu.Unlock()
		for svc := range svcs {
			change := r.lastChange(svc)
			r.ev.mu.Lock()
			same := r.ev.last[svc] == change
			r.ev.last[svc] = change
			var to []string
			for sid, s := range r.ev.subs {
				if s.svc == svc && !same {
					to = append(to, sid)
				}
			}
			r.ev.mu.Unlock()
			for _, sid := range to {
				r.ev.mu.Lock()
				s := r.ev.subs[sid]
				r.ev.mu.Unlock()
				if s != nil {
					r.notify(sid, s, change)
				}
			}
		}
	}
}
