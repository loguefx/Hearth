package cast

// DIAL: how the YouTube phone app finds a TV and starts YouTube on it. The app POSTs its
// pairing parameters; YouTube's TV interface opens with them and links up with the phone
// by itself (YouTube's own "lounge" protocol), after which the phone controls playback.

import (
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

func (r *Receiver) dial(w http.ResponseWriter, req *http.Request) {
	if !r.DIAL() {
		http.NotFound(w, req)
		return
	}
	appsURL := "http://" + net.JoinHostPort(r.LocalIP(), r.Port) + "/dial/apps/"
	switch p := strings.TrimPrefix(req.URL.Path, "/dial/"); {
	case p == "desc.xml":
		w.Header().Set("Application-URL", appsURL)
		writeXML(w, fmt.Sprintf(dialDesc, html.EscapeString(r.Host.Name()), r.dialUUID()))
	case p == "apps/YouTube" && req.Method == http.MethodGet:
		state, link := "stopped", ""
		if r.Host.YouTubeRunning() {
			state, link = "running", `<link rel="run" href="run"/>`
		}
		writeXML(w, fmt.Sprintf(dialApp, state, link))
	case p == "apps/YouTube" && req.Method == http.MethodPost:
		if !dialOriginOK(req.Header.Get("Origin")) {
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}
		ip, _ := lan(req)
		if !r.Host.Allow(ip, "The YouTube app") {
			http.Error(w, "not allowed", http.StatusForbidden)
			return
		}
		body, _ := io.ReadAll(io.LimitReader(req.Body, 4096))
		params, err := url.ParseQuery(strings.TrimSpace(string(body)))
		if err != nil {
			http.Error(w, "bad launch parameters", http.StatusBadRequest)
			return
		}
		if err := r.Host.OpenYouTube(params.Encode()); err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Location", appsURL+"YouTube/run")
		w.WriteHeader(http.StatusCreated)
	case p == "apps/YouTube/run" && req.Method == http.MethodDelete:
		r.Host.CloseYouTube()
	default:
		http.NotFound(w, req)
	}
}

// dialOriginOK: launches may come from apps (no Origin, or "package:…") or from YouTube's
// own sites, never from other web pages a browser on the network happens to show.
func dialOriginOK(origin string) bool {
	if origin == "" || strings.HasPrefix(origin, "package:") {
		return true
	}
	u, err := url.Parse(origin)
	return err == nil && u.Scheme == "https" && (u.Hostname() == "youtube.com" || strings.HasSuffix(u.Hostname(), ".youtube.com"))
}

const dialDesc = `<?xml version="1.0" encoding="utf-8"?>
<root xmlns="urn:schemas-upnp-org:device-1-0">
<specVersion><major>1</major><minor>0</minor></specVersion>
<device>
<deviceType>urn:dial-multiscreen-org:device:dial:1</deviceType>
<friendlyName>%s</friendlyName>
<manufacturer>Hearth</manufacturer><modelName>Hearth TV</modelName>
<UDN>uuid:%s</UDN>
<serviceList><service><serviceType>urn:dial-multiscreen-org:service:dial:1</serviceType><serviceId>urn:dial-multiscreen-org:serviceId:dial</serviceId><SCPDURL>/dial/scpd.xml</SCPDURL><controlURL>/dial/control</controlURL><eventSubURL></eventSubURL></service></serviceList>
</device>
</root>`

const dialApp = `<?xml version="1.0" encoding="UTF-8"?>
<service xmlns="urn:dial-multiscreen-org:schemas:dial" dialVer="2.1">
<name>YouTube</name>
<options allowStop="true"/>
<state>%s</state>
%s
</service>`
