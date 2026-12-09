// hearthd is the Hearth daemon: TV shell server, app launcher, CEC, phone remote, player.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"hearth/internal/audio"
	"hearth/internal/cast"
	"hearth/internal/display"
	"hearth/internal/livetv"
	"hearth/internal/peers"
	"hearth/internal/profiles"
	"hearth/internal/speech"
	"hearth/internal/tmdb"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"hearth/internal/api"
	"hearth/internal/catalog"
	"hearth/internal/cec"
	"hearth/internal/config"
	"hearth/internal/events"
	"hearth/internal/extension"
	"hearth/internal/input"
	"hearth/internal/jellyfin"
	"hearth/internal/launcher"
	"hearth/internal/pair"
	"hearth/internal/player"
	"hearth/internal/sysinfo"
	"hearth/internal/update"
	"hearth/internal/watch"
	"hearth/internal/web"
)

var version = "0.1.0-dev"

func main() {
	defaultData := filepath.Join(os.Getenv("HOME"), ".local", "share", "hearth")
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		defaultData = filepath.Join(x, "hearth")
	}
	var (
		dev     = flag.Bool("dev", false, "development mode: runs on a normal desktop, no virtual keyboard, trusts localhost")
		listen  = flag.String("listen", ":7300", "HTTP listen address (the device image uses :80)")
		dataDir = flag.String("data", defaultData, "settings and app data directory")
		mode    = flag.String("mode", "auto", "window mode: sway | desktop | auto")
		uiDir   = flag.String("ui", "", "serve the UI from this directory instead of the embedded copy")
		shell   = flag.Bool("shell", false, "launch the TV shell in a kiosk browser window (the device image sets this)")
		lan     = flag.Bool("lan-shell", false, "with -dev: serve the TV interface to any device on the network, unpaired (testing only)")
		event   = flag.String("event", "", "internal: forward a receiver's event to the running hearthd (spotify)")
		ctl     = flag.String("ctl", "", "send an action to the running hearthd and exit: home | menu | back | playpause | power | search")
	)
	flag.Parse()
	if *lan && !*dev {
		fmt.Fprintln(os.Stderr, "-lan-shell only works with -dev")
		os.Exit(2)
	}
	if *ctl != "" {
		os.Exit(control(*listen, *dataDir, *ctl))
	}
	if *event == "spotify" {
		os.Exit(spotifyEvent(*listen, *dataDir))
	}

	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if !*dev && update.StartupCheck(log, *dataDir) {
		reexec(log) // a fresh update failed to start twice: the previous version was restored
	}
	if err := run(log, *dev, *lan, *listen, *dataDir, *mode, *uiDir, *shell); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger, dev, lan bool, listen, dataDir, mode, uiDir string, shell bool) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if mode == "auto" {
		mode = "desktop"
		if os.Getenv("SWAYSOCK") != "" && !dev {
			mode = "sway"
		}
	}
	settingsPath := filepath.Join(dataDir, "settings.json")
	_, statErr := os.Stat(settingsPath)
	settings, err := config.Open(settingsPath)
	if err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	if os.IsNotExist(statErr) {
		// First start on this device: match defaults to the hardware.
		if hw := sysinfo.Get(); hw.LowMemory() || hw.Tier == 1 {
			_, _ = settings.Update(func(s *config.Settings) error {
				s.ReduceMotion, s.MaxRunningApps = true, 1
				return nil
			})
			log.Info("low-memory device: lighter animations, one background app", "model", hw.Model)
		}
	}
	cat, err := catalog.New()
	if err != nil {
		return err
	}
	go cat.Refresh(ctx, settings.Get().Sources)

	// Hearth's own users: the current one's history and app sign-ins.
	profs := profiles.Open(dataDir)
	ws, err := watch.Open(profs.WatchFile(profs.Current().ID))
	if err != nil {
		return err
	}

	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("bad -listen: %w", err)
	}
	shellKey, extKey := api.LoadSecrets(filepath.Join(dataDir, "secrets.json"))
	extDir := filepath.Join(dataDir, "extension")
	if err := extension.Materialize(extDir, "http://127.0.0.1:"+port, extKey); err != nil {
		return fmt.Errorf("extension: %w", err)
	}

	bus := events.New()
	launch := launcher.New(log, mode, dataDir, extDir)
	launch.MaxRunning = func() int { return settings.Get().MaxRunningApps }
	launch.SetAppData(profs.AppData(profs.Current().ID))
	launch.Shown = func(id string) { bus.Publish("launched", id) }

	runDir := filepath.Join(os.TempDir(), fmt.Sprintf("hearth-%d", os.Getuid()))
	if x := os.Getenv("XDG_RUNTIME_DIR"); x != "" {
		runDir = filepath.Join(x, "hearth")
	}
	if !dev {
		go api.CleanupPrivate()
	}
	var srv *api.Server
	play := player.New(log, runDir, mode == "sway")
	play.Before = launch.ShowPlayer
	play.Allow = func() error {
		if srv == nil {
			return nil
		}
		return srv.MayWatch()
	}
	play.Args = func() []string {
		st := settings.Get()
		args := api.SubtitleArgs(st.Accessibility)
		if dev || !st.Passthrough || srv != nil && srv.PrivateListening() {
			return args
		}
		_, codecs := audio.Receiver()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if list := audio.PreparePassthrough(ctx, codecs); list != "" {
			args = append(args, "--audio-spdif="+list)
		}
		return args
	}
	if mode == "sway" {
		play.HDRHint = func() bool { return settings.Get().Display.HDR }
		play.Match = func(fps float64, hdr bool) func() {
			d := settings.Get().Display
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			restore, changed := display.MatchVideo(ctx, fps, d.MatchRate, hdr && d.HDR)
			if changed != "" {
				log.Info("matched the video", "fps", fps, "tv", changed)
			}
			return restore
		}
	}
	// After playback, show the TV interface again where it was (the movie or show page
	// you played from), and let it refresh progress.
	play.After = func() {
		_ = launch.Home()
		bus.Publish("played", nil)
		if srv != nil {
			srv.PlaybackEnded() // a sleep timer set for "the end" fires now
		}
	}

	var kbd *input.Keyboard
	if !dev {
		if kbd, err = input.NewKeyboard("Hearth Remote"); err != nil {
			log.Warn("virtual keyboard unavailable; remote keys only reach the shell", "err", err)
			kbd = nil
		} else {
			defer kbd.Close()
		}
	}

	var uiFS fs.FS = web.FS()
	if uiDir != "" {
		uiFS = os.DirFS(uiDir)
	}

	srv = &api.Server{
		DataDir: dataDir,
		Log:     log, Version: version, Dev: dev, LANShell: lan, Port: port, UI: uiFS, Ctx: ctx,
		Settings: settings, Catalog: cat, Bus: bus, Launcher: launch, Player: play, Watch: ws,
		Jellyfin: jellyfin.New(settings, version), CEC: cec.New(log),
		Pairs: pair.Open(filepath.Join(dataDir, "devices.json")), Keyboard: kbd, ExtKey: extKey, ShellKey: shellKey,
		Profiles: profs, TMDB: tmdb.New(), Peers: peers.Open(dataDir),
		Speech: &speech.Speaker{
			Lang: func() string { return settings.Get().Language },
			Rate: func() int { return settings.Get().Accessibility.SpeakRate },
		},
	}

	// Leaving an app for Home pauses its video (Media Session pause key; music keeps going).
	launch.BeforeLeave = func(string) {
		if kbd != nil {
			_ = kbd.Tap(input.KEY_PAUSE)
			time.Sleep(150 * time.Millisecond) // let the page see it before its window hides
		}
	}
	launch.Failed = func(id, reason string) {
		name := id
		if a, ok := cat.Get(id); ok {
			name = a.Name
		}
		msg := map[string]string{"title": name + " closed unexpectedly", "detail": "Open it again to carry on."}
		if reason == "hung" {
			msg = map[string]string{"title": name + " stopped responding", "detail": "It was closed. Open it again to carry on."}
		}
		bus.Publish("notice", msg)
	}
	go launch.Watchdog(ctx)
	// The nightly system update restarts the box only while this file is absent: nothing
	// playing and no app on screen.
	go func() {
		busy := filepath.Join(runDir, "busy")
		for {
			if fg := launch.Foreground(); play.Playing() || srv.MusicPlaying() || (fg != "" && fg != "shell") {
				_ = os.WriteFile(busy, nil, 0o644)
			} else {
				_ = os.Remove(busy)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(30 * time.Second):
			}
		}
	}()
	if !dev { // on a dev PC these are the developer's own controllers
		started := time.Now()
		go input.WatchGamepads(ctx, func(a, name string) {
			bus.Publish("input", map[string]string{"action": a, "from": name})
			srv.GamepadAction(a)
		}, func(name string) {
			if time.Since(started) > 10*time.Second { // not for the ones already there at boot
				bus.Publish("notice", map[string]string{"title": "Controller connected", "detail": name})
			}
		})
	}
	play.Decorate = srv.DecorateExtras // the overlay's Watch together menu
	play.Messages = srv.OverlayMessage
	play.OnHang = func() {
		bus.Publish("notice", map[string]string{"title": "The player stopped responding", "detail": "It was closed. Press Play to try again."})
	}

	srv.CEC.OnAction = func(a string) {
		bus.Publish("input", map[string]string{"action": a, "from": "TV remote (CEC)"})
		srv.Action(a)
	}
	srv.CEC.OnStandby = func() {
		if settings.Get().CEC.PauseOnTVOff {
			_ = play.Pause()
			if kbd != nil {
				_ = kbd.Tap(input.KEY_PAUSE) // pauses web apps through Media Session
			}
		}
		bus.Publish("tv-standby", nil)
		if settings.Get().Standby.WithTV {
			srv.EnterStandby("TV off")
		}
	}
	srv.CEC.OnWake = func() { srv.Wake("TV on", true) }
	go srv.RunStandby(ctx.Done())
	go func() {
		srv.ApplyCEC()
		if st := settings.Get(); st.CEC.Enabled && st.CEC.PowerOnTV && !dev {
			_ = srv.CEC.WakeTV(st.CEC.SwitchInput)
		}
	}()

	restart := make(chan string, 1)
	srv.Restart = func() {
		select {
		case restart <- "self":
		default:
		}
	}
	srv.Updater = &update.Updater{
		Log: log.With("component", "update"), Current: version, Dev: dev, StateDir: dataDir,
		Feed:     func() string { return settings.Get().Updates.Feed },
		Channel:  func() string { return settings.Get().Updates.Channel },
		Auto:     func() bool { return settings.Get().Updates.Auto },
		Idle:     func() bool { return !play.Playing() && launch.Foreground() != "player" },
		OnStatus: func(st update.Status) { bus.Publish("update", st) },
		Restart:  func(exe string) { restart <- exe },
	}
	go srv.Updater.Run(ctx)
	go srv.RunJellyfinRemote(ctx)
	go srv.RunKidsClock(ctx)
	go srv.RunPowerLog(ctx)
	go srv.RunHomeAssistant(ctx)
	if !dev {
		go srv.RunIR(ctx)
	}

	// Live TV: HDHomeRun tuners and Jellyfin's Live TV; tuner recordings are made here.
	srv.LiveTV = &livetv.Manager{Log: log.With("component", "livetv"), Jellyfin: srv.Jellyfin,
		Tuners: func() []string { return settings.Get().Tuners },
		Hearth: &livetv.HearthChannels{C: srv.Jellyfin, Defs: func() []config.ChannelDef { return settings.Get().Channels }},
		Lists:  channelLists(settings)}
	srv.LiveTV.Rec = &livetv.Recorder{
		Log: log.With("component", "recorder"), File: filepath.Join(dataDir, "recordings.json"),
		Dir: func() string {
			if d := settings.Get().MediaDirs; len(d) > 0 {
				return d[0]
			}
			return dataDir
		},
		URL: func(ctx context.Context, ch string) (string, error) {
			_, u, _, err := srv.LiveTV.Play(ctx, ch)
			return u, err
		},
	}
	go srv.LiveTV.Rec.Run(ctx)
	srv.Jellyfin.MaxRating = func() string {
		if p := profs.Current(); p.Kids {
			return profiles.JellyfinRating(p.MaxAge)
		}
		return ""
	}

	// Casting from phone apps: DLNA renderer and DIAL (YouTube). On a dev PC only with
	// -lan-shell, so a normal dev run doesn't advertise a TV on the developer's network.
	if !dev || lan {
		idFile := filepath.Join(dataDir, "cast-uuid")
		id, _ := os.ReadFile(idFile)
		if len(strings.TrimSpace(string(id))) != 36 {
			id = []byte(cast.NewUUID())
			_ = os.WriteFile(idFile, id, 0o600)
		}
		srv.Cast = &cast.Receiver{
			Host: srv.CastHost(), Log: log.With("component", "cast"), UUID: strings.TrimSpace(string(id)), Port: port,
			LocalIP: func() string {
				if a := sysinfo.Get().Addresses; len(a) > 0 {
					return a[0]
				}
				return "127.0.0.1"
			},
			DLNA: func() bool { return settings.Get().Casting.DLNA },
			DIAL: func() bool { return settings.Get().Casting.YouTube },
		}
		go srv.Cast.Run(ctx)
		go srv.RunPeers(ctx)
	}
	ws.OnChange = srv.Changed // tell the other TVs in the house
	if !dev {                 // AirPlay speaker (shairport-sync, on the device image)
		var lastSong string
		ap := &cast.AirPlay{
			Log: log.With("component", "airplay"), RunDir: runDir,
			Name:    func() string { return settings.Get().TVName },
			Enabled: func() bool { return settings.Get().Casting.AirPlay },
			OnStart: func(device string) {
				_ = play.Pause() // the TV's own video makes way for the music
				lastSong = ""
				bus.Publish("cast", map[string]string{"from": device, "title": "Music", "via": "AirPlay"})
			},
			OnTrack: func(title, artist, _ string) {
				if song := title + "\x00" + artist; song != lastSong {
					lastSong = song
					bus.Publish("notice", map[string]string{"title": "♪ " + title, "detail": artist})
				}
			},
		}
		if cast.MirrorAvailable() {
			// AirPlay video and screen mirroring (UxPlay, on the device image): the TV's AirPlay
			// receiver for everything, music too, so iPhones see it once.
			mirror := &cast.Mirror{
				Log:     log.With("component", "airplay-video"),
				Name:    func() string { return settings.Get().TVName },
				Enabled: func() bool { return settings.Get().Casting.AirPlay },
				OnStart: func() {
					if srv.Standby() {
						srv.Wake("airplay", false)
					}
					_ = play.Pause() // the TV's own video makes way
					bus.Publish("cast", map[string]string{"from": "An Apple device", "title": "Screen", "via": "AirPlay"})
				},
				OnStop: func() { bus.Publish("home", nil) },
			}
			go mirror.Run(ctx)
		} else {
			go ap.Run(ctx) // music only
		}

		self, _ := os.Executable()
		sp := &cast.Spotify{
			Log: log.With("component", "spotify"), RunDir: runDir, Cache: filepath.Join(dataDir, "spotify"),
			Name:    func() string { return settings.Get().TVName },
			Enabled: func() bool { return settings.Get().Casting.Spotify },
			OnEvent: []string{self, "-event", "spotify", "-listen", listen, "-data", dataDir},
		}
		go sp.Run(ctx)
	}

	httpSrv := &http.Server{Addr: listen, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	shellURL := "http://127.0.0.1:" + port + "/"
	log.Info("Hearth running", "version", version, "mode", mode, "dev", dev, "tv", shellURL, "remote", "http://<this-ip>:"+port+"/remote", "data", dataDir)

	errc := make(chan error, 1)
	go func() { errc <- httpSrv.Serve(ln) }()

	// Screen mode first, so the interface starts at its final size, but never hold up
	// startup for it: the shell starts when the mode is set or after 3 s, whichever is first.
	srv.MountShares()
	displayed := make(chan struct{})
	go func() { srv.ApplyDisplay(); close(displayed) }()
	if shell {
		select {
		case <-displayed:
		case <-time.After(3 * time.Second):
		}
		if err := launch.StartShell(shellURL); err != nil {
			log.Error("could not start shell", "err", err)
		}
	}
	var restartExe string
	select {
	case <-ctx.Done():
	case restartExe = <-restart:
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	log.Info("shutting down")
	play.Stop()
	srv.CEC.Stop()
	sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err = httpSrv.Shutdown(sctx)
	if restartExe != "" {
		if kbd != nil {
			kbd.Close()
		}
		reexec(log)
	}
	return err
}

// reexec replaces this process with the (possibly just updated) binary, keeping the PID
// so systemd and the kiosk browser don't notice anything but a short pause.
func reexec(log *slog.Logger) {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err == nil {
		err = syscall.Exec(exe, os.Args, os.Environ())
	}
	log.Error("restart failed; exiting so the service manager restarts us", "err", err)
	os.Exit(75)
}

// control posts one remote action to the local daemon (used by sway key bindings).
func control(listen, dataDir, action string) int {
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		port = "7300"
	}
	_, key := api.LoadSecrets(filepath.Join(dataDir, "secrets.json"))
	body := strings.NewReader(fmt.Sprintf(`{"key":%q}`, action))
	req, _ := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+port+"/api/input", body)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hearth-Key", key)
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		fmt.Fprintln(os.Stderr, "hearthd said", resp.Status)
		return 1
	}
	return 0
}

// spotifyEvent runs as librespot's --onevent program: it passes the event (in environment
// variables) on to the running hearthd.
func spotifyEvent(listen, dataDir string) int {
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		port = "7300"
	}
	ev := map[string]string{}
	for _, k := range []string{"PLAYER_EVENT", "NAME", "ARTISTS", "ALBUM", "COVERS", "DURATION_MS", "POSITION_MS", "CLIENT_NAME", "TRACK_ID", "URI"} {
		if v := os.Getenv(k); v != "" {
			ev[strings.ToLower(k)] = v
		}
	}
	if ev["player_event"] == "" {
		return 0
	}
	_, key := api.LoadSecrets(filepath.Join(dataDir, "secrets.json"))
	b, _ := json.Marshal(ev)
	req, _ := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+port+"/api/spotify/event", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hearth-Key", key)
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		return 1
	}
	resp.Body.Close()
	return 0
}

// channelLists: Free TV and the channel lists from Settings, each kept (with its cached
// channels and guide) for as long as it stays the same.
func channelLists(settings *config.Store) func() []*livetv.M3U {
	var mu sync.Mutex
	kept := map[string]*livetv.M3U{}
	return func() []*livetv.M3U {
		st := settings.Get()
		var want []*livetv.M3U
		if cc := strings.ToLower(strings.TrimSpace(st.FreeTV)); cc != "" {
			want = append(want, &livetv.M3U{ID: "free", Title: "Free TV", NumberAt: 2000, Skip: livetv.FreeTVSkip,
				URL: "https://iptv-org.github.io/iptv/countries/" + url.PathEscape(cc) + ".m3u"})
		}
		for i, l := range st.Lists {
			want = append(want, &livetv.M3U{ID: l.ID, Title: l.Name, URL: l.URL, GuideURL: l.Guide, NumberAt: 3000 + i*1000})
		}
		mu.Lock()
		defer mu.Unlock()
		out := make([]*livetv.M3U, 0, len(want))
		next := map[string]*livetv.M3U{}
		for _, w := range want {
			key := w.ID + "|" + w.URL + "|" + w.GuideURL
			if k, ok := kept[key]; ok {
				w = k
			}
			next[key] = w
			out = append(out, w)
		}
		kept = next
		return out
	}
}
