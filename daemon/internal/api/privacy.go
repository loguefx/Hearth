package api

// Privacy: what this Hearth keeps (and where), what it sends out (to whom, when, why),
// worked out from the actual settings; and erasing one person's data without removing
// their profile.

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"hearth/internal/config"
	"hearth/internal/update"
)

type privacyKeep struct {
	What   string `json:"what"`
	Detail string `json:"detail"`
	Size   int64  `json:"size,omitempty"` // bytes on this device
}

type privacySend struct {
	To      string `json:"to"`
	What    string `json:"what"`
	When    string `json:"when"`
	Setting string `json:"setting,omitempty"` // where to turn it off
}

func dirSize(p string) int64 {
	var n int64
	_ = filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

func host(u string) string {
	if p, err := url.Parse(u); err == nil && p.Host != "" {
		return p.Hostname()
	}
	return u
}

// privacySends lists who Hearth talks to, from the settings in use.
func privacySends(st config.Settings, feed string, dev bool, jellyfin bool, x86 bool) []privacySend {
	out := []privacySend{
		{To: host(feed), What: "Asks whether a new version of Hearth is out, and downloads it. Nothing about you or what you watch.", When: "Every 6 hours", Setting: "Updates"},
	}
	if !dev {
		out = append(out,
			privacySend{To: "deb.debian.org, security.debian.org" + map[bool]string{true: "", false: ", archive.raspberrypi.com"}[x86], What: "System updates (browser, drivers, security fixes).", When: "Nightly"},
			privacySend{To: "Debian's time servers", What: "Sets the clock.", When: "At start and now and then"},
		)
		if x86 {
			out = append(out, privacySend{To: "dl.google.com", What: "Downloads the Widevine module streaming services need for protected video.", When: "Weekly"})
		}
	}
	if st.TMDBSet {
		out = append(out, privacySend{To: "api.themoviedb.org", What: "What you search for, and the titles in For You and What's new (to find where they stream and when new episodes air).", When: "When you search or open Home", Setting: "Privacy"})
	}
	if jellyfin {
		out = append(out, privacySend{To: host(st.Jellyfin.Server) + " (your Jellyfin)", What: "What you play and how far you got, so Jellyfin resumes it.", When: "While you watch"})
	}
	if len(st.Sources) > 0 {
		var hs []string
		for _, s := range st.Sources {
			hs = append(hs, host(s))
		}
		out = append(out, privacySend{To: strings.Join(hs, ", "), What: "Downloads the app lists you added to the Store.", When: "Every few hours", Setting: "Apps"})
	}
	if st.FreeTV != "" {
		out = append(out, privacySend{To: "iptv-org.github.io and each channel's broadcaster", What: "The free channel list, and the channel you're watching.", When: "When you open Live TV", Setting: "Live TV & channels"})
	}
	for _, l := range st.Lists {
		out = append(out, privacySend{To: host(l.URL), What: "Your channel list " + l.Name + ", and the channel you're watching.", When: "When you open Live TV", Setting: "Live TV & channels"})
	}
	if len(st.Tuners) > 0 {
		out = append(out, privacySend{To: "api.hdhomerun.com", What: "Your tuner's id, to get its TV guide.", When: "When you open the guide"})
	}
	if st.HomeAssistant.Webhook != "" {
		out = append(out, privacySend{To: host(st.HomeAssistant.Webhook) + " (Home Assistant)", What: "What the TV is doing: playing, paused, which app.", When: "When it changes", Setting: "Other TVs"})
	}
	if st.PartyAddress != "" {
		out = append(out, privacySend{To: host(st.PartyAddress) + " (your homelab)", What: "Watch together with friends: the video and its timing, only to people you invite.", When: "During a party", Setting: "Watch together"})
	}
	out = append(out,
		privacySend{To: "flathub.org", What: "Downloads native apps you install (Plex, Moonlight, Steam Link).", When: "When you install one"},
		privacySend{To: "Each streaming service", What: "Netflix, YouTube and the rest are their own websites, under their own privacy policies. Hearth reads what's playing to make Continue watching, and keeps that here.", When: "While you use them"},
	)
	return out
}

func (s *Server) privacy(w http.ResponseWriter, r *http.Request) {
	st := s.Settings.Get()
	var keep []privacyKeep
	people := s.Profiles.List()
	var watchN, watchSize, appSize int64
	var apps []string
	seenApp := map[string]bool{}
	for _, p := range people {
		if b, err := os.ReadFile(s.Profiles.WatchFile(p.ID)); err == nil {
			watchSize += int64(len(b))
			var list []json.RawMessage
			if json.Unmarshal(b, &list) == nil {
				watchN += int64(len(list))
			}
		}
		dir := s.Profiles.AppData(p.ID)
		des, _ := os.ReadDir(dir)
		for _, d := range des {
			if !d.IsDir() || strings.HasPrefix(d.Name(), "_") {
				continue
			}
			appSize += dirSize(filepath.Join(dir, d.Name()))
			name := d.Name()
			if a, ok := s.Catalog.Get(name); ok {
				name = a.Name
			}
			if !seenApp[name] {
				seenApp[name] = true
				apps = append(apps, name)
			}
		}
	}
	keep = append(keep, privacyKeep{What: "Profiles", Detail: plural(len(people), "profile") + ", their colours and kids rules. The parent PIN is stored scrambled (hashed)."})
	if st.HistoryEnabled {
		what := plural(int(watchN), "show or film") + " you've started, per profile."
		if watchN == 0 {
			what = "Nothing yet: what you start watching is kept here, per profile."
		}
		keep = append(keep, privacyKeep{What: "Continue watching", Detail: what + " Shared only with the other Hearth TVs you linked.", Size: watchSize})
	} else {
		keep = append(keep, privacyKeep{What: "Continue watching", Detail: "Off: Hearth isn't keeping what you watch."})
	}
	if len(apps) > 0 {
		keep = append(keep, privacyKeep{What: "App sign-ins", Detail: "Cookies and saved sign-ins for " + strings.Join(apps, ", ") + ", kept for each profile separately.", Size: appSize})
	}
	jf := 0
	for _, p := range people {
		if p.JellyfinUser != "" {
			jf++
		}
	}
	if s.Jellyfin.Connected() {
		jf = max(jf, 1)
	}
	if jf > 0 {
		keep = append(keep, privacyKeep{What: "Jellyfin", Detail: plural(jf, "sign-in") + " (a token from your server, not your password)."})
	}
	if n := len(s.Pairs.List()); n > 0 {
		keep = append(keep, privacyKeep{What: "Paired phones", Detail: plural(n, "phone") + " that can use the remote. Remove them in Remotes."})
	}
	if s.Peers != nil {
		if n := len(s.Peers.List()); n > 0 {
			keep = append(keep, privacyKeep{What: "Linked TVs", Detail: plural(n, "other Hearth") + " in your home, sharing profiles and Continue watching."})
		}
	}
	if len(st.Shares) > 0 {
		keep = append(keep, privacyKeep{What: "Network folders", Detail: plural(len(st.Shares), "folder") + "; passwords in a file only Hearth can read."})
	}
	if st.TMDBSet {
		keep = append(keep, privacyKeep{What: "TMDB key", Detail: "The key you entered for finding films and shows."})
	}
	if !s.Dev {
		keep = append(keep, privacyKeep{What: "System logs", Detail: "What Hearth and the system did, for fixing problems: at most 64 MB, oldest dropped first. Leaves the TV only if you download diagnostics."})
	}

	feed := st.Updates.Feed
	if feed == "" {
		feed = update.DefaultFeed
	}
	if feed == "" {
		feed = "github.com"
	}
	writeJSON(w, map[string]any{
		"keeps": keep,
		"sends": privacySends(st, feed, s.Dev, s.Jellyfin.Connected(), isX86()),
	})
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return itoa(n) + " " + strings.Replace(word+"s", "show or films", "shows and films", 1)
}

func isX86() bool { return runtime.GOARCH == "amd64" }

// profileErase erases one person's data and keeps their profile: Continue watching,
// web app sign-ins and the Jellyfin link.
func (s *Server) profileErase(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	p, found := s.Profiles.Get(req.ID)
	if !found {
		jsonErr(w, http.StatusBadRequest, "no such profile")
		return
	}
	s.profileMu.Lock()
	defer s.profileMu.Unlock()
	current := s.Profiles.Current().ID == p.ID
	if current {
		s.Player.Stop()
		s.Launcher.SetAppData(s.Profiles.AppData(p.ID)) // closes every open app
		s.Watch.Clear("")
		if _, err := s.Settings.Update(func(st *config.Settings) error {
			st.Jellyfin = config.Jellyfin{Server: st.Jellyfin.Server, DeviceID: st.Jellyfin.DeviceID}
			return nil
		}); err != nil {
			jsonErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		_ = os.Remove(s.Profiles.WatchFile(p.ID))
		s.Profiles.SetJellyfin(p.ID, config.Jellyfin{})
	}
	if err := eraseAppData(s.Profiles.AppData(p.ID)); err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.Log.Info("profile data erased", "profile", p.Name)
	s.Bus.Publish("profiles", nil)
	s.Bus.Publish("state", nil)
	s.Bus.Publish("continue", nil)
	ok(w)
}

// eraseAppData deletes every web app's data in dir. The TV interface's own browser
// profile (_shell, in the default profile's folder) stays.
func eraseAppData(dir string) error {
	des, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, d := range des {
		if d.Name() == "_shell" {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, d.Name())); err != nil {
			return err
		}
	}
	return nil
}
