// hearthd is the Hearth daemon: TV shell server, app launcher, CEC, phone remote, player.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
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
	)
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if !*dev && update.StartupCheck(log, *dataDir) {
		reexec(log) // a fresh update failed to start twice: the previous version was restored
	}
	if err := run(log, *dev, *listen, *dataDir, *mode, *uiDir, *shell); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger, dev bool, listen, dataDir, mode, uiDir string, shell bool) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if mode == "auto" {
		mode = "desktop"
		if os.Getenv("SWAYSOCK") != "" && !dev {
			mode = "sway"
		}
	}
	settings, err := config.Open(filepath.Join(dataDir, "settings.json"))
	if err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	cat, err := catalog.New()
	if err != nil {
		return err
	}
	go cat.Refresh(ctx, settings.Get().Sources)

	ws, err := watch.Open(filepath.Join(dataDir, "watch.json"))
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

	runDir := filepath.Join(os.TempDir(), fmt.Sprintf("hearth-%d", os.Getuid()))
	if x := os.Getenv("XDG_RUNTIME_DIR"); x != "" {
		runDir = filepath.Join(x, "hearth")
	}
	play := player.New(log, runDir, mode == "sway")
	play.Before = launch.ShowPlayer
	play.After = func() {
		_ = launch.Home()
		bus.Publish("home", nil)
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

	srv := &api.Server{
		Log: log, Version: version, Dev: dev, Port: port, UI: uiFS, Ctx: ctx,
		Settings: settings, Catalog: cat, Bus: bus, Launcher: launch, Player: play, Watch: ws,
		Jellyfin: jellyfin.New(settings, version), CEC: cec.New(log),
		Pairs: pair.Open(filepath.Join(dataDir, "devices.json")), Keyboard: kbd, ExtKey: extKey, ShellKey: shellKey,
	}

	srv.CEC.OnAction = srv.Action
	srv.CEC.OnStandby = func() {
		if settings.Get().CEC.PauseOnTVOff {
			_ = play.Pause()
			if kbd != nil {
				_ = kbd.Tap(input.KEY_PAUSE) // pauses web apps through Media Session
			}
		}
		bus.Publish("tv-standby", nil)
	}
	go func() {
		srv.ApplyCEC()
		if st := settings.Get(); st.CEC.Enabled && st.CEC.PowerOnTV && !dev {
			_ = srv.CEC.WakeTV(st.CEC.SwitchInput)
		}
	}()

	restart := make(chan string, 1)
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

	httpSrv := &http.Server{Addr: listen, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	shellURL := "http://127.0.0.1:" + port + "/"
	log.Info("Hearth running", "version", version, "mode", mode, "dev", dev, "tv", shellURL, "remote", "http://<this-ip>:"+port+"/remote", "data", dataDir)

	if shell {
		if err := launch.StartShell(shellURL); err != nil {
			log.Error("could not start shell", "err", err)
		}
	}

	errc := make(chan error, 1)
	go func() { errc <- httpSrv.Serve(ln) }()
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
