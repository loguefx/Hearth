// Package update keeps hearthd current over the network.
//
// A release feed is a folder on any web server (GitHub Releases works) holding one signed
// manifest per channel, e.g. <feed>/stable.json. The manifest lists one binary per
// platform with its SHA-256. The manifest is signed with the project's ed25519 key and the
// public half is compiled into every build, so devices only ever install builds you signed.
//
// Install: download → verify hash → keep the current binary as .old → swap → restart.
// Rollback: a "pending" marker counts start attempts; if the new version fails to come up
// healthy twice, the previous binary is restored (here on start, and by the systemd
// ExecStartPre hook for crashes that happen before Go code runs).
package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Set at build time with -ldflags "-X hearth/internal/update.PublicKey=... -X ...DefaultFeed=...".
var (
	PublicKey   = ""
	DefaultFeed = ""
)

type Asset struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type Release struct {
	Version   string           `json:"version"`
	Channel   string           `json:"channel"`
	Notes     string           `json:"notes"`
	Published time.Time        `json:"published"`
	Assets    map[string]Asset `json:"assets"` // key: "linux/amd64", "linux/arm64"
}

// Signed is the file served by the feed.
type Signed struct {
	Payload   string `json:"payload"`   // base64 of the Release JSON
	Signature string `json:"signature"` // base64 ed25519 signature of the decoded payload
}

type Status struct {
	Current    string     `json:"current"`
	Latest     string     `json:"latest,omitempty"`
	Available  bool       `json:"available"`
	Notes      string     `json:"notes,omitempty"`
	Checked    *time.Time `json:"checked,omitempty"`
	State      string     `json:"state"` // idle | checking | downloading | installing | restarting | error
	Progress   float64    `json:"progress,omitempty"`
	Error      string     `json:"error,omitempty"`
	Configured bool       `json:"configured"`
	CanInstall bool       `json:"canInstall"`
	Reason     string     `json:"reason,omitempty"` // why it can't install
	Feed       string     `json:"feed,omitempty"`
}

type Updater struct {
	Log      *slog.Logger
	Current  string
	Dev      bool
	StateDir string
	Feed     func() string // configured feed URL ("" = DefaultFeed)
	Channel  func() string
	Auto     func() bool
	Idle     func() bool      // true when nothing is playing, so an install won't interrupt
	OnStatus func(Status)     // status changes (pushed to the TV UI)
	Restart  func(exe string) // graceful shutdown + re-exec, provided by main
	client   *http.Client
	exe      string

	mu     sync.Mutex
	status Status
	latest *Release
}

func (u *Updater) init() {
	if u.client == nil {
		u.client = &http.Client{Timeout: 30 * time.Minute}
	}
	if u.exe == "" {
		exe, _ := os.Executable()
		u.exe, _ = filepath.EvalSymlinks(exe)
	}
}

func (u *Updater) feed() string {
	f := strings.TrimSpace(u.Feed())
	if f == "" {
		f = DefaultFeed
	}
	return strings.TrimRight(f, "/")
}

func (u *Updater) Status() Status {
	u.init()
	u.mu.Lock()
	s := u.status
	u.mu.Unlock()
	s.Current = u.Current
	s.Feed = u.feed()
	s.Configured = s.Feed != "" && PublicKey != ""
	s.CanInstall, s.Reason = u.canInstall()
	if s.State == "" {
		s.State = "idle"
	}
	return s
}

func (u *Updater) canInstall() (bool, string) {
	switch {
	case u.Dev:
		return false, "Updates don't install in dev mode (it would replace your build)."
	case PublicKey == "":
		return false, "This build has no update signing key."
	case u.feed() == "":
		return false, "No update feed is set."
	}
	if err := syscall.Access(filepath.Dir(u.exe), 2 /* W_OK */); err != nil {
		return false, "Hearth can't write to " + filepath.Dir(u.exe) + "."
	}
	return true, ""
}

func (u *Updater) set(f func(*Status)) {
	u.mu.Lock()
	f(&u.status)
	u.mu.Unlock()
	if u.OnStatus != nil {
		u.OnStatus(u.Status())
	}
}

// Check fetches and verifies the manifest for the configured channel.
func (u *Updater) Check(ctx context.Context) (Status, error) {
	u.init()
	feed := u.feed()
	if feed == "" || PublicKey == "" {
		return u.Status(), errors.New("updates are not configured for this build")
	}
	u.set(func(s *Status) { s.State, s.Error = "checking", "" })
	rel, err := u.fetch(ctx, feed+"/"+u.Channel()+".json")
	if err != nil {
		u.set(func(s *Status) {
			now := time.Now()
			s.State, s.Error, s.Checked = "error", err.Error(), &now
		})
		return u.Status(), err
	}
	avail := Newer(rel.Version, u.Current)
	if _, ok := rel.Assets[platform()]; !ok {
		avail = false
	}
	u.mu.Lock()
	u.latest = rel
	u.mu.Unlock()
	u.set(func(s *Status) {
		now := time.Now()
		s.State, s.Checked, s.Latest, s.Notes, s.Available = "idle", &now, rel.Version, rel.Notes, avail
	})
	return u.Status(), nil
}

func (u *Updater) fetch(ctx context.Context, url string) (*Release, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	resp, err := u.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("can't reach the update server: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("update server said HTTP %d", resp.StatusCode)
	}
	var sm Signed
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&sm); err != nil {
		return nil, fmt.Errorf("bad manifest: %w", err)
	}
	return Verify(sm, PublicKey)
}

// Verify checks the signature and returns the release it covers.
func Verify(sm Signed, pubB64 string) (*Release, error) {
	pub, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return nil, errors.New("invalid built-in public key")
	}
	payload, err1 := base64.StdEncoding.DecodeString(sm.Payload)
	sig, err2 := base64.StdEncoding.DecodeString(sm.Signature)
	if err1 != nil || err2 != nil || !ed25519.Verify(pub, payload, sig) {
		return nil, errors.New("manifest signature is not valid — refusing to update")
	}
	var rel Release
	if err := json.Unmarshal(payload, &rel); err != nil {
		return nil, fmt.Errorf("bad manifest payload: %w", err)
	}
	return &rel, nil
}

// Install downloads, verifies and swaps in the latest release, then restarts.
func (u *Updater) Install(ctx context.Context) error {
	u.init()
	if ok, why := u.canInstall(); !ok {
		return errors.New(why)
	}
	u.mu.Lock()
	rel := u.latest
	busy := u.status.State == "downloading" || u.status.State == "installing"
	u.mu.Unlock()
	if busy {
		return errors.New("an update is already in progress")
	}
	if rel == nil || !Newer(rel.Version, u.Current) {
		return errors.New("no newer version available")
	}
	asset, ok := rel.Assets[platform()]
	if !ok {
		return fmt.Errorf("no build for %s in this release", platform())
	}

	newPath := u.exe + ".new"
	if err := u.download(ctx, asset, newPath); err != nil {
		os.Remove(newPath)
		u.set(func(s *Status) { s.State, s.Error = "error", err.Error() })
		return err
	}
	u.set(func(s *Status) { s.State, s.Progress = "installing", 1 })
	oldPath := u.exe + ".old"
	_ = os.Remove(oldPath)
	if err := os.Link(u.exe, oldPath); err != nil { // keep the running binary as the fallback
		if err := copyFile(u.exe, oldPath); err != nil {
			u.set(func(s *Status) { s.State, s.Error = "error", "couldn't keep a backup: "+err.Error() })
			return err
		}
	}
	if err := os.Rename(newPath, u.exe); err != nil {
		u.set(func(s *Status) { s.State, s.Error = "error", err.Error() })
		return err
	}
	writeNews(u.StateDir, News{Version: rel.Version, From: u.Current, Notes: rel.Notes, At: time.Now().UTC()})
	if err := writePending(u.StateDir, pending{From: u.Current, To: rel.Version}); err != nil {
		u.Log.Warn("could not write pending marker", "err", err)
	}
	u.Log.Info("update installed, restarting", "from", u.Current, "to", rel.Version)
	u.set(func(s *Status) { s.State = "restarting" })
	if u.Restart != nil {
		go u.Restart(u.exe)
	}
	return nil
}

func (u *Updater) download(ctx context.Context, a Asset, dst string) error {
	u.set(func(s *Status) { s.State, s.Progress, s.Error = "downloading", 0, "" })
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	resp, err := u.client.Do(req)
	if err != nil {
		return fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download failed: HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	var n int64
	buf := make([]byte, 256<<10)
	last := time.Now()
	for {
		k, rerr := resp.Body.Read(buf)
		if k > 0 {
			if _, err := f.Write(buf[:k]); err != nil {
				return err
			}
			h.Write(buf[:k])
			n += int64(k)
			if a.Size > 0 && n > a.Size {
				return errors.New("download is larger than the manifest says")
			}
			if time.Since(last) > 300*time.Millisecond && a.Size > 0 {
				last = time.Now()
				p := float64(n) / float64(a.Size)
				u.set(func(s *Status) { s.Progress = p })
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return fmt.Errorf("download interrupted: %w", rerr)
		}
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, a.SHA256) {
		return errors.New("downloaded file doesn't match its checksum — not installing")
	}
	return f.Sync()
}

// Run checks periodically and, with auto-update on, installs when the TV is idle.
func (u *Updater) Run(ctx context.Context) {
	u.init()
	go u.healthy(ctx)
	timer := time.NewTimer(2 * time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if s, err := u.Check(ctx); err == nil && s.Available && s.CanInstall && u.Auto() {
			u.Log.Info("update available", "version", s.Latest)
			for ctx.Err() == nil && !u.Idle() {
				select {
				case <-ctx.Done():
				case <-time.After(5 * time.Minute):
				}
			}
			if ctx.Err() == nil {
				_ = u.Install(ctx)
			}
		}
		timer.Reset(6 * time.Hour)
	}
}

// --- rollback ----------------------------------------------------------------------

type pending struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Attempts int    `json:"attempts"`
}

// News: what the TV shows once after an update ("Hearth updated to 0.3.0" and its notes),
// or that an update didn't start and the previous version came back.
type News struct {
	Version    string    `json:"version"`
	From       string    `json:"from"`
	Notes      string    `json:"notes"`
	At         time.Time `json:"at"`
	RolledBack bool      `json:"rolledBack,omitempty"`
}

func newsPath(dir string) string { return filepath.Join(dir, "update-news.json") }

func writeNews(dir string, n News) {
	b, _ := json.Marshal(n)
	_ = os.WriteFile(newsPath(dir), b, 0o644)
}

// ReadNews returns the update news not yet shown (ok false when there's none).
func ReadNews(dir string) (News, bool) {
	var n News
	b, err := os.ReadFile(newsPath(dir))
	if err != nil || json.Unmarshal(b, &n) != nil {
		return n, false
	}
	return n, true
}

// NewsSeen forgets the news once the TV showed it.
func NewsSeen(dir string) { _ = os.Remove(newsPath(dir)) }

func pendingPath(dir string) string { return filepath.Join(dir, "update-pending.json") }

func writePending(dir string, p pending) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, _ := json.Marshal(p)
	return os.WriteFile(pendingPath(dir), b, 0o644)
}

// StartupCheck runs first thing in main. It counts start attempts of a freshly installed
// version and restores the previous binary after repeated failures. It returns true when
// it rolled back (main should then re-exec).
func StartupCheck(log *slog.Logger, stateDir string) (rolledBack bool) {
	b, err := os.ReadFile(pendingPath(stateDir))
	if err != nil {
		return false
	}
	var p pending
	if json.Unmarshal(b, &p) != nil {
		os.Remove(pendingPath(stateDir))
		return false
	}
	p.Attempts++
	exe, _ := os.Executable()
	exe, _ = filepath.EvalSymlinks(exe)
	if p.Attempts > 2 {
		if _, err := os.Stat(exe + ".old"); err == nil {
			if err := os.Rename(exe+".old", exe); err == nil {
				log.Error("update failed to start twice; rolled back", "bad", p.To, "restored", p.From)
				writeNews(stateDir, News{Version: p.From, From: p.To, At: time.Now().UTC(), RolledBack: true})
				os.Remove(pendingPath(stateDir))
				return true
			}
		}
		os.Remove(pendingPath(stateDir))
		return false
	}
	_ = writePending(stateDir, p)
	return false
}

// healthy clears the pending marker once the new version has run for a while.
func (u *Updater) healthy(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-time.After(90 * time.Second):
		if _, err := os.Stat(pendingPath(u.StateDir)); err == nil {
			os.Remove(pendingPath(u.StateDir))
			u.Log.Info("update confirmed healthy", "version", u.Current)
		}
	}
}

// --- helpers -----------------------------------------------------------------------

func platform() string { return runtime.GOOS + "/" + runtime.GOARCH }

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// Newer reports whether version a is newer than b (semver: MAJOR.MINOR.PATCH[-pre]).
func Newer(a, b string) bool { return compare(a, b) > 0 }

func compare(a, b string) int {
	pa, prea := parse(a)
	pb, preb := parse(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			if pa[i] > pb[i] {
				return 1
			}
			return -1
		}
	}
	switch {
	case prea == preb:
		return 0
	case prea == "": // release beats pre-release
		return 1
	case preb == "":
		return -1
	case prea > preb:
		return 1
	}
	return -1
}

func parse(v string) ([3]int, string) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	core, pre, _ := strings.Cut(v, "-")
	var out [3]int
	for i, p := range strings.SplitN(core, ".", 3) {
		out[i], _ = strconv.Atoi(p)
	}
	return out, pre
}
