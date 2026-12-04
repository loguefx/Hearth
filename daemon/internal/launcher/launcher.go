// Package launcher starts and switches between apps.
//
// Mode "sway" (on the device): every app gets its own sway workspace, the shell lives on
// workspace "shell", and Home just switches back to it. Apps keep running in the background
// up to MaxRunning, after which the least recently used one is closed.
//
// Mode "desktop" (development on a normal PC): apps open as ordinary windows.
package launcher

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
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
	profiles          string // browser data of each app (per Hearth profile)
	shellProfile      string // the TV interface's own browser data
	extDir            string
	MaxRunning        func() int
	extraFlags        []string
	// Shown is called once a newly opened app's window is up and in front (sway mode).
	Shown func(id string)
	// BeforeLeave runs just before Home replaces an app on screen (pause its video).
	BeforeLeave func(id string)
	// Failed is called when the app on screen crashed or stopped responding and was
	// closed; Hearth is back on Home. reason: "crashed" | "hung".
	Failed func(id, reason string)

	// ready receives "the page has drawn" from the companion extension while an app opens.
	ready chan struct{}

	mu      sync.Mutex
	running map[string]*proc // app id -> process
	lru     []string         // most recent last
	seq     int              // bumped by every Open and Home: who asked to be in front last
}

type proc struct {
	cmd      *exec.Cmd
	url      string
	category string
	hosts    []string      // web hosts the app's pages are on (heartbeats are matched by host)
	done     chan struct{} // closed when the process has exited
	closing  bool          // Close asked it to stop (not a crash)
	alive    time.Time     // last heartbeat from the companion extension
}

func New(log *slog.Logger, mode, dataDir, extDir string) *Launcher {
	l := &Launcher{
		log:          log.With("component", "launcher"),
		Mode:         mode,
		profiles:     filepath.Join(dataDir, "profiles"),
		shellProfile: filepath.Join(dataDir, "profiles", "_shell"),
		extDir:       extDir,
		running:      map[string]*proc{},
		ready:        make(chan struct{}, 1),
		MaxRunning:   func() int { return 2 },
	}
	l.browser, l.browserIsChromium = findBrowser()
	if mode == "sway" && !l.browserIsChromium {
		// On the TV, apps must be frameless Chromium windows; never fall back to a desktop browser.
		l.browser = ""
	}
	if f := os.Getenv("HEARTH_CHROMIUM_FLAGS"); f != "" {
		l.extraFlags = strings.Fields(f)
	}
	if l.browser == "" {
		l.log.Error("chromium not found: streaming apps can't open (install chromium)")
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

	l.mu.Lock()
	l.seq++
	seq := l.seq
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
		if l.Mode == "sway" && os.Getenv("DISPLAY") == "" {
			// X11-only apps (Plex HTPC) draw through sway's XWayland.
			cmd.Env = append(os.Environ(), "DISPLAY=:0")
		}
	case url != "":
		if l.browser == "" {
			return fmt.Errorf("Chromium is missing, so %s can't open", app.Name)
		}
		cmd = exec.Command(l.browser, l.browserArgs(app, url)...)
	default:
		return fmt.Errorf("%s has nothing to launch", app.Name)
	}
	l.evict()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	l.log.Info("opened", "app", app.ID, "url", url)
	pr := &proc{cmd: cmd, url: url, category: app.Category, hosts: appHosts(app, url), done: make(chan struct{})}
	l.mu.Lock()
	l.running[app.ID] = pr
	l.mu.Unlock()
	go l.watch(app.ID, pr)
	l.touch(app.ID)
	if l.Mode == "sway" {
		// Hearth's "Opening…" splash stays up until the app has drawn its window, instead
		// of an empty screen while the browser starts.
		// Web apps with the companion extension say when their page has drawn; wait for
		// that, so the TV goes from Hearth's splash straight to the app, never a blank page.
		waitReady := len(app.Command) == 0 && l.browserIsChromium && l.extDir != ""
		go l.place(app.ID, cmd, seq, waitReady)
	}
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
	l.linkWidevine(l.appDir(app.ID))
	args := []string{
		"--user-data-dir=" + l.appDir(app.ID),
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
			"--user-data-dir=" + l.shellProfile,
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

// Home shows the Hearth home screen. Apps keep running in the background, paused (music
// apps keep playing), so going back to one is instant and picks up where you were.
func (l *Launcher) Home() error {
	if l.Mode != "sway" {
		return nil
	}
	l.mu.Lock()
	l.seq++
	l.mu.Unlock()
	if fg := l.Foreground(); fg != "" && fg != "shell" && fg != "player" && l.BeforeLeave != nil {
		l.mu.Lock()
		p := l.running[fg]
		l.mu.Unlock()
		if p != nil && p.category != "music" {
			l.BeforeLeave(fg)
		}
	}
	return l.swaymsg("workspace shell")
}

// Screen turns the display output off (standby) or back on. Sway mode only.
func (l *Launcher) Screen(on bool) error {
	if l.Mode != "sway" {
		return nil
	}
	if on {
		return l.swaymsg("output * power on")
	}
	return l.swaymsg("output * power off")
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
	if p != nil {
		p.closing = true
	}
	l.mu.Unlock()
	if p != nil && p.cmd.Process != nil {
		_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-p.done:
		case <-time.After(3 * time.Second):
			_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
		}
	}
}

// watch is the one waiter per app process. An app that exits by itself (a crash) is
// forgotten, so opening it again starts it fresh instead of showing an empty screen; if
// it was on screen, Hearth goes Home and says what happened.
func (l *Launcher) watch(id string, p *proc) {
	err := p.cmd.Wait()
	close(p.done)
	l.mu.Lock()
	mine := l.running[id] == p
	if mine {
		delete(l.running, id)
		l.lru = remove(l.lru, id)
	}
	unexpected := mine && !p.closing
	l.mu.Unlock()
	if !unexpected {
		return
	}
	l.log.Warn("app exited unexpectedly", "app", id, "err", err)
	if l.Mode == "sway" && l.Foreground() == id {
		_ = l.Home()
		if l.Failed != nil {
			l.Failed(id, "crashed")
		}
	}
}

// Alive records a heartbeat from a page on host (the companion extension sends one every
// few seconds from each app's page).
func (l *Launcher) Alive(host string) {
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, p := range l.running {
		for _, h := range p.hosts {
			if host == h || strings.HasSuffix(host, "."+h) {
				p.alive = time.Now()
			}
		}
	}
}

// Watchdog closes the app on screen if its page stops responding (no heartbeat for
// hangAfter) and goes back Home. Only apps that have sent heartbeats are watched.
func (l *Launcher) Watchdog(ctx context.Context) {
	const hangAfter = 30 * time.Second
	if l.Mode != "sway" {
		return
	}
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	last := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		fg := l.Foreground()
		l.mu.Lock()
		p := l.running[fg]
		if p != nil && fg != last && !p.alive.IsZero() {
			p.alive = time.Now() // just came to the front: pages in the background tick slowly
		}
		hung := p != nil && !p.alive.IsZero() && time.Since(p.alive) > hangAfter
		l.mu.Unlock()
		last = fg
		if hung {
			l.log.Warn("app stopped responding; closing it", "app", fg)
			l.Close(fg)
			_ = l.Home()
			if l.Failed != nil {
				l.Failed(fg, "hung")
			}
		}
	}
}

// appHosts: the web hosts an app lives on (catalog hosts plus its start URL's host).
func appHosts(app catalog.App, u string) []string {
	var out []string
	for _, h := range append(append([]string{}, app.Hosts...), u, app.URL) {
		if strings.Contains(h, "://") {
			if pu, err := url.Parse(h); err == nil {
				h = pu.Hostname()
			}
		}
		h = strings.TrimPrefix(strings.ToLower(h), "www.")
		if h != "" && !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return out
}

// SignOut closes an app and deletes its browser profile: cookies, saved sign-ins, settings.
// The next open starts like the first time, at the service's sign-in page.
func (l *Launcher) SignOut(id string) error {
	if id == "" || id == "_shell" || strings.ContainsAny(id, "/\\.") {
		return fmt.Errorf("invalid app")
	}
	l.Close(id)
	dir := l.appDir(id)
	// Chromium can take a moment to let go of its files after it exits.
	var err error
	for i := 0; i < 10; i++ {
		if err = os.RemoveAll(dir); err == nil {
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	return err
}

func (l *Launcher) appDir(id string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return filepath.Join(l.profiles, id)
}

// SetAppData switches to another Hearth profile's app sign-ins: every open app closes
// first (it belongs to the previous person).
func (l *Launcher) SetAppData(dir string) {
	for _, id := range l.Running() {
		l.Close(id)
	}
	l.mu.Lock()
	l.profiles = dir
	l.mu.Unlock()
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

// place waits for the app's first window, moves it to the app's own workspace and, unless
// something else was opened (or Home pressed) meanwhile, brings it to the front.
func (l *Launcher) place(id string, cmd *exec.Cmd, seq int, waitReady bool) {
	pgid := cmd.Process.Pid // Setpgid: every process the app starts is in this group
	ws := "workspace app-" + id
	select { // forget a signal left over from an earlier app
	case <-l.ready:
	default:
	}
	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		p := l.running[id]
		l.mu.Unlock()
		if p == nil || p.cmd != cmd {
			return // closed before it showed up
		}
		if pid := windowInGroup(pgid); pid > 0 {
			move := fmt.Sprintf("[pid=%d] move container to workspace app-%s", pid, id)
			l.mu.Lock()
			front := l.seq == seq
			l.mu.Unlock()
			if front && !waitReady {
				move += "; " + ws
			}
			if err := l.swaymsg(move); err != nil {
				l.log.Warn("placing window", "app", id, "err", err)
			}
			if front && waitReady {
				select {
				case <-l.ready:
				case <-time.After(8 * time.Second): // a slow site, or no extension: show it anyway
				}
				l.mu.Lock()
				front = l.seq == seq && l.running[id] != nil && l.running[id].cmd == cmd
				l.mu.Unlock()
				if front {
					_ = l.swaymsg(ws)
				}
			}
			if front && l.Shown != nil {
				l.Shown(id)
			}
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	l.mu.Lock()
	front := l.seq == seq
	l.mu.Unlock()
	if front {
		_ = l.swaymsg(ws)
		if l.Shown != nil {
			l.Shown(id)
		}
	}
}

// PageReady: the companion extension says the app's page has loaded and drawn.
func (l *Launcher) PageReady() {
	l.log.Debug("page ready")
	select {
	case l.ready <- struct{}{}:
	default:
	}
}

// windowInGroup returns the pid of a sway window whose process is in process group pgid.
func windowInGroup(pgid int) int {
	out, err := swayCmd("-t", "get_tree", "-r").Output()
	if err != nil {
		return 0
	}
	var root swayNode
	if json.Unmarshal(out, &root) != nil {
		return 0
	}
	var found int
	var walk func(n *swayNode)
	walk = func(n *swayNode) {
		if found != 0 {
			return
		}
		if n.PID > 0 && (n.PID == pgid || processGroup(n.PID) == pgid) {
			found = n.PID
			return
		}
		for i := range n.Nodes {
			walk(&n.Nodes[i])
		}
		for i := range n.Floating {
			walk(&n.Floating[i])
		}
	}
	walk(&root)
	return found
}

type swayNode struct {
	PID      int        `json:"pid"`
	Nodes    []swayNode `json:"nodes"`
	Floating []swayNode `json:"floating_nodes"`
}

// processGroup reads a process's group id from /proc/<pid>/stat.
func processGroup(pid int) int {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0
	}
	// "pid (comm) state ppid pgrp …"; comm may contain spaces, so start after the last ')'.
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return 0
	}
	f := strings.Fields(s[i+1:])
	if len(f) < 3 {
		return 0
	}
	n, _ := strconv.Atoi(f[2])
	return n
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
