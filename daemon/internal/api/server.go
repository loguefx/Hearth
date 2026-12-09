// Package api is the HTTP server for the TV shell, the phone remote and the browser extension.
package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"hearth/internal/cast"
	"hearth/internal/livetv"
	"hearth/internal/peers"
	"hearth/internal/profiles"
	"hearth/internal/speech"
	"hearth/internal/tmdb"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"hearth/internal/catalog"
	"hearth/internal/cec"
	"hearth/internal/config"
	"hearth/internal/events"
	"hearth/internal/input"
	"hearth/internal/jellyfin"
	"hearth/internal/launcher"
	"hearth/internal/pair"
	"hearth/internal/player"
	"hearth/internal/update"
	"hearth/internal/watch"
)

type Server struct {
	Log      *slog.Logger
	Version  string
	DataDir  string // settings and app data
	Dev      bool
	LANShell bool // dev only: other PCs on the network get the TV interface too
	Port     string
	UI       fs.FS
	Settings *config.Store
	Catalog  *catalog.Catalog
	Bus      *events.Bus
	Launcher *launcher.Launcher
	Player   *player.Player
	Watch    *watch.Store
	Jellyfin *jellyfin.Client
	LiveTV   *livetv.Manager
	CEC      *cec.Manager
	Pairs    *pair.Store
	Updater  *update.Updater
	Keyboard *input.Keyboard // nil in dev mode: keys go to the shell over SSE instead
	ExtKey   string
	Ctx      context.Context

	ShellKey  string
	Cast      *cast.Receiver // DLNA and YouTube (DIAL) receivers; nil when not running
	Profiles  *profiles.Store
	TMDB      *tmdb.Client
	profileMu sync.Mutex
	jfMu      sync.Mutex

	Peers       *peers.Store // the other Hearth TVs in the house
	peer        peerState
	tg          together      // watch together (Jellyfin SyncPlay)
	pt          partyState    // watch together between Hearth TVs
	slp         sleepState    // the sleep timer
	fy          forYouCache   // the For You Home's rows
	sp          spotifyState  // Spotify Connect: what plays
	pl          privateListen // private listening on a phone
	par         parental      // kids profiles: parent PIN unlock, time limits
	lc          liveCache     // the guide last shown (for "record")
	irl         irLearn       // learning an IR remote
	dlMu        sync.Mutex
	downloading map[string]bool // Flathub apps being installed
	sb          standby         // instant-on standby state
	pwr         powerLog        // hours on / asleep / in deep sleep
	pairLimit   rateLimit       // pairing starts
	setup       setupState      // phone setup (and its hotspot)

	castMu      sync.Mutex
	castDecided map[string]bool      // guest address → allowed (answered on the TV)
	castAsks    map[string]chan bool // open "may this device cast?" questions
	phoneIPs    map[string]time.Time // addresses paired phones were last seen at
	Speech      *speech.Speaker      // spoken feedback (Accessibility)
	// Restart reloads hearthd in place (same PID), e.g. after restoring a backup.
	Restart func()

	jfCache []watch.Entry
	jfAt    time.Time
}

func randKey() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// LoadSecrets reads (or creates) the shell cookie value and extension key, so they
// survive restarts and updates: the kiosk page and the browser extension keep working.
func LoadSecrets(path string) (shellKey, extKey string) {
	var sec struct{ Shell, Ext string }
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &sec)
	}
	if len(sec.Shell) < 32 || len(sec.Ext) < 32 {
		sec.Shell, sec.Ext = randKey(), randKey()
		_ = config.WriteJSON(path, sec)
	}
	return sec.Shell, sec.Ext
}

func (s *Server) Handler() http.Handler {
	if s.ShellKey == "" {
		s.ShellKey = randKey()
	}
	mux := http.NewServeMux()

	// Open endpoints (phone pairing).
	mux.HandleFunc("GET /api/hello", s.hello)
	mux.HandleFunc("POST /api/pair/start", s.pairStart)
	mux.HandleFunc("POST /api/pair/finish", s.pairFinish)
	mux.HandleFunc("POST /api/pair/accept", s.pairAccept)
	mux.HandleFunc("GET "+peers.HelloPath, s.peerHello)
	mux.HandleFunc("GET /party/stream/{key}", s.partyStream) // the key is the password
	// Friends in other houses (your homelab forwards /party/ here): the invite, and for a
	// joined friend's TV only what following a party needs (friends.go).
	mux.HandleFunc("GET /party/hello", s.partyPublicHello)
	mux.HandleFunc("GET /party/j/{code}", s.partyInvitePage)
	mux.HandleFunc("POST /party/j/{code}/join", s.partyFriendJoin)
	mux.HandleFunc("GET /party/f/api/party/feed", s.friendOnly(s.partyFeed))
	mux.HandleFunc("GET /party/f/api/party/clock", s.friendOnly(s.partyClock))
	mux.HandleFunc("POST /party/f/api/party/report", s.friendOnly(s.partyReport))
	mux.HandleFunc("POST /party/f/api/party/control", s.friendOnly(s.partyControlAPI))
	mux.HandleFunc("POST /party/f/api/party/switch", s.friendOnly(s.partySwitch))
	mux.HandleFunc("GET /party/f/party/stream/{key}", s.partyStream)

	// Authenticated API.
	api := http.NewServeMux()
	api.HandleFunc("GET /api/events", s.Bus.ServeSSE)
	api.HandleFunc("GET /api/state", s.state)
	api.HandleFunc("POST /api/settings", s.updateSettings)
	api.HandleFunc("GET /api/catalog", s.catalogList)
	api.HandleFunc("POST /api/catalog/refresh", s.catalogRefresh)
	api.HandleFunc("POST /api/apps/install", s.appInstall)
	api.HandleFunc("POST /api/apps/uninstall", s.appUninstall)
	api.HandleFunc("POST /api/apps/order", s.appOrder)
	api.HandleFunc("POST /api/apps/open", s.appOpen)
	api.HandleFunc("POST /api/apps/signout", s.appSignOut)
	api.HandleFunc("GET /api/continue", s.continueList)
	api.HandleFunc("POST /api/continue/open", s.continueOpen)
	api.HandleFunc("POST /api/continue/remove", s.continueRemove)
	api.HandleFunc("POST /api/watch/report", s.watchReport)
	api.HandleFunc("POST /api/watch/clear", s.watchClear)
	api.HandleFunc("POST /api/jellyfin/login", s.jfLogin)
	api.HandleFunc("POST /api/jellyfin/logout", s.jfLogout)
	api.HandleFunc("POST /api/jellyfin/play", s.jfPlay)
	api.HandleFunc("GET /api/jellyfin/image", s.jfImage)
	api.HandleFunc("GET /api/jellyfin/home", s.jfHome)
	api.HandleFunc("GET /api/featured", s.featured)
	api.HandleFunc("GET /api/whatsnew", s.whatsNew)
	api.HandleFunc("POST /api/pair/invite", s.pairInvite)
	api.HandleFunc("GET /api/nowplaying", s.nowPlaying)
	api.HandleFunc("POST /api/search/tv", s.searchTV)
	api.HandleFunc("POST /api/search/key", s.searchKey)
	api.HandleFunc("POST /api/search/open", s.searchOpen)
	api.HandleFunc("POST /api/cast/answer", s.castAnswer)
	api.HandleFunc("GET /api/profiles", s.profileList)
	api.HandleFunc("POST /api/profiles", s.profileAdd)
	api.HandleFunc("POST /api/profiles/update", s.profileUpdate)
	api.HandleFunc("POST /api/profiles/remove", s.profileRemove)
	api.HandleFunc("POST /api/profiles/switch", s.profileSwitch)
	api.HandleFunc("POST /api/profiles/rules", s.profileRules)
	api.HandleFunc("POST /api/parent/unlock", s.parentUnlock)
	api.HandleFunc("POST /api/parent/pin", s.parentPIN)
	api.HandleFunc("POST /api/parent/extend", s.parentExtend)
	api.HandleFunc("POST /api/player/seek", s.playerSeek)
	api.HandleFunc("POST /api/app/config", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Host, URL string }
		if !readJSON(w, r, &req) {
			return
		}
		zoom, resume := 1.0, 0.0 // sites that aren't apps: as they are
		if a, found := s.Catalog.ForHost(strings.TrimPrefix(strings.ToLower(req.Host), "www.")); found {
			zoom = a.PageZoom()
			resume = s.resumeAt(a.ID, req.URL)
		}
		writeJSON(w, map[string]float64{"zoom": zoom, "resume": resume})
	})
	api.HandleFunc("POST /api/app/alive", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Host string }
		if readJSON(w, r, &req) {
			s.Launcher.Alive(req.Host)
			ok(w)
		}
	})
	api.HandleFunc("POST /api/app/ready", func(w http.ResponseWriter, r *http.Request) {
		s.Log.Info("app page ready")
		s.Launcher.PageReady()
		ok(w)
	})
	api.HandleFunc("GET /api/jellyfin/library", s.jfLibrary)
	api.HandleFunc("GET /api/jellyfin/item", s.jfItem)
	api.HandleFunc("GET /api/jellyfin/discover", s.jfDiscover)
	api.HandleFunc("GET /api/search", s.search)
	api.HandleFunc("GET /api/files", s.files)
	api.HandleFunc("POST /api/files/play", s.filePlay)
	api.HandleFunc("POST /api/input", s.inputKey)
	api.HandleFunc("POST /api/input/text", s.inputText)
	api.HandleFunc("POST /api/cast", s.cast)
	api.HandleFunc("POST /api/home", s.home)
	api.HandleFunc("GET /api/devices", s.devices)
	api.HandleFunc("POST /api/devices/remove", s.deviceRemove)
	api.HandleFunc("GET /api/cec", s.cecStatus)
	api.HandleFunc("POST /api/cec/action", s.cecAction)
	api.HandleFunc("GET /api/system", s.system)
	api.HandleFunc("POST /api/system/power", s.power)
	api.HandleFunc("GET /api/timezone", s.timezone)
	api.HandleFunc("GET /api/system/slots", s.systemSlots)
	api.HandleFunc("POST /api/sdk/{call}", s.sdkCall)
	api.HandleFunc("GET /api/spotify", s.spotifyGet)
	api.HandleFunc("POST /api/homeassistant", s.haSet)
	api.HandleFunc("GET /api/diagnostics", s.diagnostics)
	api.HandleFunc("GET /api/backup", s.backupDownload)
	api.HandleFunc("POST /api/backup/restore", s.backupRestore)
	api.HandleFunc("POST /api/system/reset", s.factoryReset)
	api.HandleFunc("POST /api/speak", s.speak)
	api.HandleFunc("GET /api/news", s.news)
	api.HandleFunc("GET /api/power", s.power7)
	api.HandleFunc("GET /api/hwcheck", s.hwCheck)
	api.HandleFunc("POST /api/hwcheck", s.hwAnswer)
	api.HandleFunc("POST /api/news/seen", s.newsSeen)
	api.HandleFunc("GET /api/privacy", s.privacy)
	api.HandleFunc("POST /api/profiles/erase", s.profileErase)
	api.HandleFunc("GET /api/shares", s.sharesGet)
	api.HandleFunc("POST /api/shares", s.shareAdd)
	api.HandleFunc("POST /api/shares/remove", s.shareRemove)
	api.HandleFunc("POST /api/shares/retry", s.shareRetry)
	api.HandleFunc("GET /api/install", s.installState)
	api.HandleFunc("POST /api/install", s.installStart)
	api.HandleFunc("GET /api/ir", s.irState)
	api.HandleFunc("POST /api/ir/learn", s.irLearnStart)
	api.HandleFunc("POST /api/ir/stop", s.irLearnStop)
	api.HandleFunc("POST /api/ir/save", s.irSave)
	api.HandleFunc("POST /api/ir/test-scan", s.irTestScan)
	api.HandleFunc("GET /api/livetv", s.liveGuide)
	api.HandleFunc("POST /api/livetv/play", s.livePlay)
	api.HandleFunc("POST /api/livetv/record", s.liveRecord)
	api.HandleFunc("GET /api/livetv/recordings", s.liveRecordings)
	api.HandleFunc("POST /api/livetv/cancel", s.liveCancel)
	api.HandleFunc("POST /api/livetv/tuner", s.liveTuner)
	api.HandleFunc("GET /api/listen", s.listen)
	api.HandleFunc("POST /api/listen/stop", s.listenStop)
	api.HandleFunc("POST /api/spotify/event", s.spotifyEvent)
	api.HandleFunc("GET /api/together", s.togetherState)
	api.HandleFunc("POST /api/together/start", s.togetherStart)
	api.HandleFunc("POST /api/together/join", s.togetherJoin)
	api.HandleFunc("POST /api/together/leave", s.togetherLeave)
	api.HandleFunc("GET /api/peers", s.peerList)
	api.HandleFunc("POST /api/peers/link/start", s.peerLinkStart)
	api.HandleFunc("POST /api/peers/link/finish", s.peerLinkFinish)
	api.HandleFunc("POST /api/peers/unlink", s.peerUnlink)
	api.HandleFunc("POST /api/peers/move", s.peerMove)
	api.HandleFunc("POST /api/peer/linkback", s.peerLinkBack)
	api.HandleFunc("POST /api/peer/forget", s.peerForget)
	api.HandleFunc("GET /api/peer/sync", s.peerSync)
	api.HandleFunc("POST /api/peer/nudge", s.peerNudge)
	api.HandleFunc("POST /api/peer/play", s.peerPlay)
	api.HandleFunc("GET /api/party", s.partyGet)
	api.HandleFunc("POST /api/party/start", s.partyStart)
	api.HandleFunc("POST /api/party/add", s.partyAdd)
	api.HandleFunc("POST /api/party/join", s.partyJoin)
	api.HandleFunc("POST /api/party/leave", s.partyLeave)
	api.HandleFunc("POST /api/party/end", s.partyEnd)
	api.HandleFunc("GET /api/party/now", s.partyNow)       // phones listening: the party's clock
	api.HandleFunc("GET /api/party/listen", s.partyListen) // phones listening: the sound
	api.HandleFunc("POST /api/party/control", s.partyControlAPI)
	api.HandleFunc("POST /api/party/switch", s.partySwitch)
	api.HandleFunc("POST /api/party/invite", s.partyInvite)     // from the hosting TV
	api.HandleFunc("POST /api/party/announce", s.partyAnnounce) // from a linked TV
	api.HandleFunc("GET /api/party/feed", s.partyFeed)          // member TVs
	api.HandleFunc("GET /api/party/clock", s.partyClock)
	api.HandleFunc("POST /api/party/report", s.partyReport)
	api.HandleFunc("POST /api/party/mydelay", s.partyMyDelay) // from the hosting TV
	api.HandleFunc("POST /api/party/soundcheck", s.partySoundCheck)
	api.HandleFunc("POST /api/party/move", s.partyMove)
	api.HandleFunc("POST /api/party/friends", s.partyFriends)
	api.HandleFunc("POST /api/party/join-link", s.partyJoinLink)
	api.HandleFunc("POST /api/party/address-test", s.partyAddressTest)
	api.HandleFunc("POST /api/party/web", s.partyWeb) // streaming pages in a party (extension)
	api.HandleFunc("POST /api/party/wall", s.partyWall)
	api.HandleFunc("GET /api/party/find", s.partyFind)
	api.HandleFunc("POST /api/party/queue", s.partyQueue)
	api.HandleFunc("POST /api/party/resume", s.partyResume)
	api.HandleFunc("POST /api/party/forget", s.partyForget)
	api.HandleFunc("GET /api/party/subs", s.partySubs)
	api.HandleFunc("POST /api/party/music", s.partyMusic)
	api.HandleFunc("GET /api/sleep", s.sleepAPI)
	api.HandleFunc("GET /api/foryou", s.forYou)
	api.HandleFunc("POST /api/foryou/open", s.forYouOpen)
	api.HandleFunc("GET /api/watchlist", s.watchlistAPI)
	api.HandleFunc("POST /api/watchlist", s.watchlistAPI)
	api.HandleFunc("GET /api/channels", s.channelsGet)
	api.HandleFunc("POST /api/channels", s.channelsSave)
	api.HandleFunc("POST /api/fireplace", s.fireplaceAPI)
	api.HandleFunc("POST /api/sleep", s.sleepAPI)
	api.HandleFunc("POST /api/setup/start", s.setupStart)
	api.HandleFunc("POST /api/setup/stop", s.setupStop)
	api.HandleFunc("GET /api/standby", s.standbyAPI)
	api.HandleFunc("POST /api/standby", s.standbyAPI)
	api.HandleFunc("POST /api/timezone", s.setTimezone)
	api.HandleFunc("GET /api/sound", s.sound)
	api.HandleFunc("POST /api/sound", s.setSound)
	api.HandleFunc("GET /api/display", s.display)
	api.HandleFunc("POST /api/display", s.setDisplay)
	api.HandleFunc("GET /api/bluetooth", s.bluetoothStatus)
	api.HandleFunc("POST /api/bluetooth", s.bluetoothAction)
	api.HandleFunc("GET /api/wifi", s.wifiList)
	api.HandleFunc("POST /api/wifi/connect", s.wifiConnect)
	api.HandleFunc("GET /api/update", s.updateStatus)
	api.HandleFunc("POST /api/update/check", s.updateCheck)
	api.HandleFunc("POST /api/update/install", s.updateInstall)
	mux.Handle("/api/", s.requireAuth(s.parentGate(api)))

	// Casting receivers (DLNA, DIAL): reachable by any device on the home network.
	if s.Cast != nil {
		mux.Handle("/dlna/", s.Cast.Handler())
		mux.Handle("/dial/", s.Cast.Handler())
	}

	// Static UI.
	static := http.FileServerFS(s.UI)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if s.captivePortal(w, r) {
			return
		}
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			if !s.isLocalShell(r) {
				http.Redirect(w, r, "/remote", http.StatusFound)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "sb_shell", Value: s.ShellKey, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		}
		if r.URL.Path == "/remote" {
			r.URL.Path = "/remote.html"
		}
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		static.ServeHTTP(w, r)
	})
	return securityHeaders(mux)
}

func securityHeaders(h http.Handler) http.Handler {
	_ = mime.AddExtensionType(".woff2", "font/woff2")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		h.ServeHTTP(w, r)
	})
}

func isLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// isLocalShell: a loopback request whose Host header is a loopback name (blocks DNS rebinding).
func (s *Server) isLocalShell(r *http.Request) bool {
	if s.Dev && s.LANShell {
		return true // dev testing from another PC (-lan-shell): no pairing at all
	}
	if !isLoopback(r) {
		return false
	}
	h := r.Host
	if hh, _, err := net.SplitHostPort(h); err == nil {
		h = hh
	}
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

// requireAuth admits: the shell (cookie), the extension (key header), paired phones (token cookie),
// and in dev mode any loopback request. State-changing requests must be JSON, which plain
// cross-site forms can't send, so other web pages in the browser can't drive the API.
func (s *Server) requireAuth(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			jsonErr(w, http.StatusUnsupportedMediaType, "JSON required")
			return
		}
		if s.authorized(r) {
			h.ServeHTTP(w, r)
			return
		}
		jsonErr(w, http.StatusUnauthorized, "not paired")
	})
}

func (s *Server) authorized(r *http.Request) bool {
	if s.isLocalShell(r) {
		if s.Dev {
			return true
		}
		if k := r.Header.Get("X-Hearth-Key"); k != "" && k == s.ExtKey {
			return true
		}
		if c, err := r.Cookie("sb_shell"); err == nil && c.Value == s.ShellKey {
			return true
		}
	}
	if c, err := r.Cookie("sb_token"); err == nil {
		if _, ok := s.Pairs.Check(c.Value); ok {
			s.seenPhone(r)
			return true
		}
	}
	return false
}

// --- helpers -------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func jsonErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v); err != nil {
		jsonErr(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return false
	}
	return true
}

func ok(w http.ResponseWriter) { writeJSON(w, map[string]bool{"ok": true}) }

func (s *Server) toast(title, detail string) {
	s.Bus.Publish("toast", map[string]string{"title": title, "detail": detail})
}
