// Package launcher starts and switches between apps.
//
// Mode "sway" (on the device): every app gets its own sway workspace, the shell lives on
// workspace "shell", and Home just switches back to it. Apps keep running in the background
// up to MaxRunning, after which the least recently used one is closed.
//
// Mode "desktop" (development on a normal PC): apps open as ordinary windows.
package launcher

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"hearth/internal/catalog"
)

type Launcher struct {
	log               *slog.Logger
	Mode              string // sway | desktop
	browser           string
	browserIsChromium bool
	profiles          string
	extDir            string
	MaxRunning        func() int
	extraFlags        []string

	mu      sync.Mutex
	running map[string]*proc // app id -> process
	lru     []string         // most recent last
}

type proc struct {
	cmd *exec.Cmd
	url string
}

func New(log *slog.Logger, mode, dataDir, extDir string) *Launcher {
	l := &Launcher{
		log:        log.With("component", "launcher"),
		Mode:       mode,
		profiles:   filepath.Join(dataDir, "profiles"),
		extDir:     extDir,
		running:    map[string]*proc{},
		MaxRunning: func() int { return 2 },
	}
	l.browser, l.browserIsChromium = findBrowser()
	if f := os.Getenv("HEARTH_CHROMIUM_FLAGS"); f != "" {
		l.extraFlags = strings.Fields(f)
	}
	if l.browser == "" {
		l.log.Warn("no browser found; web apps cannot open (install chromium)")
	} else if !l.browserIsChromium {
		l.log.Warn("chromium not found, using fallback browser: no watch tracking, no TV user agent", "browser", l.browser)
	}
	return l
}

func findBrowser() (string, bool) {
	for _, b := range []string{"chromium", "chromium-browser", "google-chrome-stable", "google-chrome", "brave-browser", "brave"} {
		if p, err := exec.LookPath(b); err == nil {
			return p, true
		}
	}
	if p, err := exec.LookPath("firefox"); err == nil {
		return p, false
	}
	return "", false
}

func (l *Launcher) BrowserInfo() (string, bool) { return filepath.Base(l.browser), l.browserIsChromium }

// Open launches app (or switches to it). A non-empty url deep-links into the app.
func (l *Launcher) Open(app catalog.App, url string) error {
	if url == "" {
		url = app.URL
	}
	l.mu.Lock()
	p, running := l.running[app.ID]
	l.mu.Unlock()

	if running && l.Mode == "sway" && (url == p.url || url == app.URL) {
		l.touch(app.ID)
		return l.swaymsg("workspace app-" + app.ID)
	}
	if running {
		l.Close(app.ID)
	}

	var cmd *exec.Cmd
	switch {
	case len(app.Command) > 0:
		cmd = exec.Command(app.Command[0], app.Command[1:]...)
	case url != "":
		if l.browser == "" {
			return fmt.Errorf("no browser installed")
		}
		cmd = exec.Command(l.browser, l.browserArgs(app, url)...)
	default:
		return fmt.Errorf("%s has nothing to launch", app.Name)
	}
	l.evict()
	if l.Mode == "sway" {
		_ = l.swaymsg("workspace app-" + app.ID)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	l.log.Info("opened", "app", app.ID, "url", url)
	l.mu.Lock()
	l.running[app.ID] = &proc{cmd: cmd, url: url}
	l.mu.Unlock()
	l.touch(app.ID)
	go func(id string, c *exec.Cmd) {
		_ = c.Wait()
		l.mu.Lock()
		if cur, ok := l.running[id]; ok && cur.cmd == c {
			delete(l.running, id)
			l.lru = remove(l.lru, id)
		}
		l.mu.Unlock()
	}(app.ID, cmd)
	return nil
}

func (l *Launcher) browserArgs(app catalog.App, url string) []string {
	if !l.browserIsChromium {
		return []string{"--new-window", url}
	}
	l.linkWidevine(filepath.Join(l.profiles, app.ID))
	args := []string{
		"--user-data-dir=" + filepath.Join(l.profiles, app.ID),
		"--app=" + url,
		"--class=sb-" + app.ID,
		"--no-first-run", "--no-default-browser-check", "--noerrdialogs",
		"--disable-session-crashed-bubble", "--disable-infobars", "--disable-translate",
		"--password-store=basic", "--autoplay-policy=no-user-gesture-required",
		"--disable-features=DisableLoadExtensionCommandLineSwitch,Translate,MediaRouter",
		"--ozone-platform-hint=auto",
	}
	if l.extDir != "" {
		args = append(args, "--load-extension="+l.extDir)
	}
	if app.UserAgent != "" {
		args = append(args, "--user-agent="+app.UserAgent)
	}
	// Websites made for a mouse (Netflix, Hulu, …): the remote's arrows move between links
	// and buttons, OK clicks. Leanback apps (YouTube's TV interface) handle arrows themselves.
	if app.Kind == "web" {
		args = append(args, "--enable-spatial-navigation")
	}
	if l.Mode == "sway" {
		args = append(args, "--kiosk", "--ozone-platform=wayland")
	}
	return append(args, l.extraFlags...)
}

// linkWidevine points a Chromium profile at the system Widevine CDM (/opt/WidevineCdm on
// every Hearth device) using the same hint file Chromium's component updater writes, so
// DRM services work without relying on distro-specific Chromium build options.
func (l *Launcher) linkWidevine(profile string) {
	dir := os.Getenv("HEARTH_WIDEVINE_DIR")
	if dir == "" {
		dir = "/opt/WidevineCdm"
	}
	if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err != nil {
		return
	}
	hintDir := filepath.Join(profile, "WidevineCdm")
	if err := os.MkdirAll(hintDir, 0o755); err != nil {
		return
	}
	hint, _ := json.Marshal(map[string]string{"Path": dir})
	_ = os.WriteFile(filepath.Join(hintDir, "latest-component-updated-widevine-cdm"), hint, 0o644)
}

// ShellArgs returns the command used to show the TV interface itself.
func (l *Launcher) StartShell(shellURL string) error {
	if l.browser == "" || !l.browserIsChromium {
		return fmt.Errorf("chromium is required for the shell")
	}
	go l.superviseShell(shellURL)
	return nil
}

// superviseShell keeps the TV interface running, backing off if it keeps crashing.
func (l *Launcher) superviseShell(shellURL string) {
	backoff := time.Second
	for {
		_ = l.swaymsg("workspace shell")
		args := []string{
			"--user-data-dir=" + filepath.Join(l.profiles, "_shell"),
			"--app=" + shellURL, "--class=sb-shell", "--kiosk",
			"--no-first-run", "--noerrdialogs", "--disable-session-crashed-bubble",
			"--disable-infobars", "--disable-translate", "--ozone-platform-hint=auto",
			"--disable-pinch", "--overscroll-history-navigation=0", "--password-store=basic",
		}
		if l.Mode == "sway" {
			args = append(args, "--ozone-platform=wayland")
		}
		cmd := exec.Command(l.browser, append(args, l.extraFlags...)...)
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
		started := time.Now()
		err := cmd.Start()
		if err == nil {
			err = cmd.Wait()
		}
		if time.Since(started) > time.Minute {
			backoff = time.Second
		} else if backoff < 30*time.Second {
			backoff *= 2
		}
		l.log.Error("shell exited, restarting", "err", err, "retry_in", backoff)
		time.Sleep(backoff)
	}
}

// Home shows the Hearth home screen. Apps keep running in the background.
func (l *Launcher) Home() error {
	if l.Mode != "sway" {
		return nil
	}
	return l.swaymsg("workspace shell")
}

// ShowPlayer switches to the native player workspace.
func (l *Launcher) ShowPlayer() {
	if l.Mode == "sway" {
		_ = l.swaymsg("workspace player")
	}
}

func (l *Launcher) Close(id string) {
	l.mu.Lock()
	p := l.running[id]
	delete(l.running, id)
	l.lru = remove(l.lru, id)
	l.mu.Unlock()
	if p != nil && p.cmd.Process != nil {
		_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGTERM)
		done := make(chan struct{})
		go func() { _, _ = p.cmd.Process.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
		}
	}
}

func (l *Launcher) Running() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string{}, l.lru...)
}

// Foreground returns the app currently shown, or "" for the shell (sway mode only).
func (l *Launcher) Foreground() string {
	if l.Mode != "sway" {
		return ""
	}
	out, err := swayCmd("-t", "get_workspaces", "-r").Output()
	if err != nil {
		return ""
	}
	var ws []struct {
		Name    string `json:"name"`
		Focused bool   `json:"focused"`
	}
	_ = json.Unmarshal(out, &ws)
	for _, w := range ws {
		if w.Focused {
			return strings.TrimPrefix(w.Name, "app-")
		}
	}
	return ""
}

func (l *Launcher) touch(id string) {
	l.mu.Lock()
	l.lru = append(remove(l.lru, id), id)
	l.mu.Unlock()
}

func (l *Launcher) evict() {
	for {
		l.mu.Lock()
		max := l.MaxRunning()
		if max < 1 {
			max = 1
		}
		if len(l.lru) < max {
			l.mu.Unlock()
			return
		}
		oldest := l.lru[0]
		l.mu.Unlock()
		l.log.Info("closing least recently used app", "app", oldest)
		l.Close(oldest)
	}
}

func (l *Launcher) swaymsg(cmd string) error {
	if l.Mode != "sway" {
		return nil
	}
	out, err := swayCmd(cmd).CombinedOutput()
	if err != nil {
		return fmt.Errorf("swaymsg %q: %v: %s", cmd, err, out)
	}
	return nil
}

func remove(list []string, s string) []string {
	out := list[:0]
	for _, v := range list {
		if v != s {
			out = append(out, v)
		}
	}
	return out
}

// swayCmd runs swaymsg against the kiosk session. When hearthd runs as a system service,
// SWAYSOCK isn't inherited, so find the socket in the user's runtime dir.
func swayCmd(args ...string) *exec.Cmd {
	cmd := exec.Command("swaymsg", args...)
	if os.Getenv("SWAYSOCK") == "" {
		dir := os.Getenv("XDG_RUNTIME_DIR")
		if dir == "" {
			dir = fmt.Sprintf("/run/user/%d", os.Getuid())
		}
		if socks, _ := filepath.Glob(filepath.Join(dir, "sway-ipc.*.sock")); len(socks) > 0 {
			cmd.Env = append(os.Environ(), "SWAYSOCK="+socks[len(socks)-1])
		}
	}
	return cmd
}
