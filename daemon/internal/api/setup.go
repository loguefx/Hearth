package api

// Set up from a phone: the TV shows a QR code; the phone pairs with a one-time code and
// walks through Wi-Fi, the TV's name, apps, Jellyfin and the people in the house. A TV with
// no network makes its own Wi-Fi first (see network.Hotspot).

import (
	"net"
	"net/http"
	"strings"
	"sync"

	"hearth/internal/network"
	"hearth/internal/sysinfo"
)

type setupState struct {
	mu       sync.Mutex
	hotspot  bool
	joining  bool // the TV is joining the home Wi-Fi: don't start the hotspot meanwhile
	ssid     string
	password string
}

func (s *Server) hotspotOn() bool {
	s.setup.mu.Lock()
	defer s.setup.mu.Unlock()
	return s.setup.hotspot
}

func (s *Server) setupLink(base string) string {
	return base + "#pair=" + s.Pairs.Invite() + "&setup=1"
}

// setupStart (TV): how a phone can reach this TV for setup.
func (s *Server) setupStart(w http.ResponseWriter, r *http.Request) {
	if s.Settings.Get().SetupDone {
		jsonErr(w, http.StatusConflict, "already set up")
		return
	}
	if s.hotspotOn() {
		s.setup.mu.Lock()
		ssid, pass := s.setup.ssid, s.setup.password
		s.setup.mu.Unlock()
		writeJSON(w, map[string]string{"mode": "hotspot", "ssid": ssid, "password": pass,
			"wifiQR": network.WifiQR(ssid, pass), "url": s.setupLink("http://" + network.HotspotIP + "/remote")})
		return
	}
	s.setup.mu.Lock()
	joining := s.setup.joining
	s.setup.mu.Unlock()
	if joining {
		writeJSON(w, map[string]string{"mode": "joining"})
		return
	}
	online := len(sysinfo.Get().Addresses) > 0
	st := network.GetStatus(r.Context())
	if online || s.Dev || !st.Available {
		writeJSON(w, map[string]any{"mode": "lan", "url": s.setupLink(s.remoteURL()), "online": online})
		return
	}
	if err := s.startHotspot(r); err != nil {
		writeJSON(w, map[string]any{"mode": "none", "error": "Couldn't start Hearth's own Wi-Fi: " + err.Error()})
		return
	}
	s.setupStart(w, r) // now answers with the hotspot
}

func (s *Server) startHotspot(r *http.Request) error {
	ssid, pass, err := network.Hotspot(r.Context())
	if err != nil {
		s.Log.Warn("setup hotspot", "err", err)
		return err
	}
	s.setup.mu.Lock()
	s.setup.hotspot, s.setup.ssid, s.setup.password = true, ssid, pass
	s.setup.mu.Unlock()
	s.Log.Info("setup hotspot on", "ssid", ssid)
	return nil
}

// setupStop (TV): "use the remote instead".
func (s *Server) setupStop(w http.ResponseWriter, r *http.Request) {
	s.stopHotspot(r)
	ok(w)
}

func (s *Server) stopHotspot(r *http.Request) {
	s.setup.mu.Lock()
	was := s.setup.hotspot
	s.setup.hotspot = false
	s.setup.mu.Unlock()
	if was {
		network.StopHotspot(r.Context())
		s.Log.Info("setup hotspot off")
	}
}

// captivePortal: while the setup hotspot is on, a phone's "is there internet?" check (or
// any page it opens) is sent to the setup page, which phones show as a sign-in page.
func (s *Server) captivePortal(w http.ResponseWriter, r *http.Request) bool {
	if !s.hotspotOn() {
		return false
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host == network.HotspotIP || host == "localhost" || strings.HasPrefix(host, "127.") {
		return false
	}
	http.Redirect(w, r, s.setupLink("http://"+network.HotspotIP+"/remote"), http.StatusFound)
	return true
}
