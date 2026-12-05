// Package catalog is the app store: the built-in catalog plus user-added sources.
package catalog

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

//go:embed official.json
var officialJSON []byte

// App is one entry in a catalog.
type App struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"` // streaming | live | media | music | games | tools
	Kind     string `json:"kind"`     // native | web | leanback | custom | hearth (a Hearth app)
	// SDK: what a Hearth app may use through window.hearth (see docs/apps.md):
	// profile, continue, player, notify.
	SDK []string `json:"sdk,omitempty"`
	// Zoom: page zoom on the TV (1.25 = 125 %). 0 = the default: 1.25 for websites made for
	// a mouse, 1 for TV interfaces (leanback).
	Zoom float64 `json:"zoom,omitempty"`
	// Flatpak: a native TV app installed from Flathub on demand (official catalog only).
	Flatpak string `json:"flatpak,omitempty"`
	// PerArch: where a native app comes from on each CPU, when that differs (Steam Link:
	// Flathub on PCs, Valve's own Raspberry Pi build on the Pi image). Official catalog only.
	PerArch map[string]NativeSource `json:"perArch,omitempty"`
	// Arch: the CPUs it runs on ("amd64", "arm64"); empty = all.
	Arch        []string `json:"arch,omitempty"`
	URL         string   `json:"url,omitempty"`
	UserAgent   string   `json:"userAgent,omitempty"`
	Hosts       []string `json:"hosts,omitempty"`
	Command     []string `json:"command,omitempty"`
	Color       string   `json:"color"`
	Ink         string   `json:"ink"`
	Description string   `json:"description"`
	MaxQuality  string   `json:"maxQuality"`
	Casting     string   `json:"casting"`
	Remote      string   `json:"remote"`
	Size        string   `json:"size"`
	Live        bool     `json:"live,omitempty"`
	Builtin     bool     `json:"builtin,omitempty"`
	Source      string   `json:"source"`
}

type Catalog struct {
	mu       sync.RWMutex
	official []App
	sources  map[string][]App
	errors   map[string]string
	client   *http.Client
}

func New() (*Catalog, error) {
	var apps []App
	if err := json.Unmarshal(officialJSON, &apps); err != nil {
		return nil, fmt.Errorf("official catalog: %w", err)
	}
	for i := range apps {
		apps[i].Source = "official"
		apps[i].forArch(runtime.GOARCH)
		if apps[i].Flatpak != "" {
			apps[i].Command = []string{"flatpak", "run", apps[i].Flatpak}
		}
	}
	return &Catalog{
		official: apps,
		sources:  map[string][]App{},
		errors:   map[string]string{},
		client:   &http.Client{Timeout: 10 * time.Second},
	}, nil
}

// Refresh fetches every extra source. A failing source keeps its last good copy.
func (c *Catalog) Refresh(ctx context.Context, sources []string) {
	for _, src := range sources {
		apps, err := c.fetch(ctx, src)
		c.mu.Lock()
		if err != nil {
			c.errors[src] = err.Error()
		} else {
			delete(c.errors, src)
			c.sources[src] = apps
		}
		c.mu.Unlock()
	}
	c.mu.Lock()
	for src := range c.sources {
		if !contains(sources, src) {
			delete(c.sources, src)
			delete(c.errors, src)
		}
	}
	c.mu.Unlock()
}

// SDKPermissions are what Hearth apps can ask for.
var SDKPermissions = []string{"profile", "continue", "player", "notify"}

func (c *Catalog) fetch(ctx context.Context, src string) ([]App, error) {
	u, err := url.Parse(src)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("source must be an http(s) URL")
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var apps []App
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&apps); err != nil {
		return nil, fmt.Errorf("bad catalog JSON: %w", err)
	}
	out := apps[:0]
	for _, a := range apps {
		if a.ID == "" || a.Name == "" {
			continue
		}
		// Remote catalogs may only describe web apps; they can't run commands on this device.
		if a.Kind != "web" && a.Kind != "leanback" && a.Kind != "custom" && a.Kind != "hearth" {
			continue
		}
		a.Command, a.Builtin, a.Source, a.Flatpak, a.PerArch = nil, false, src, "", nil // no installs from community catalogs
		if a.Kind == "custom" || a.Kind == "hearth" {
			a.Kind = "web"
		}
		a.SDK = slices.DeleteFunc(a.SDK, func(p string) bool { return !slices.Contains(SDKPermissions, p) })
		out = append(out, a)
	}
	return out, nil
}

// All returns official apps followed by source apps (an official id always wins).
func (c *Catalog) All() []App {
	c.mu.RLock()
	defer c.mu.RUnlock()
	seen := map[string]bool{}
	out := make([]App, 0, len(c.official))
	for _, a := range c.official {
		seen[a.ID] = true
		out = append(out, a)
	}
	for _, apps := range c.sources {
		for _, a := range apps {
			if !seen[a.ID] {
				seen[a.ID] = true
				out = append(out, a)
			}
		}
	}
	return out
}

func (c *Catalog) Errors() map[string]string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	m := map[string]string{}
	for k, v := range c.errors {
		m[k] = v
	}
	return m
}

func (c *Catalog) Get(id string) (App, bool) {
	for _, a := range c.All() {
		if a.ID == id {
			return a, true
		}
	}
	return App{}, false
}

// ForHost maps a page host (from the watch-tracking extension) to an app.
// An exact host match wins; otherwise the most specific suffix match does
// (so tv.youtube.com is YouTube TV, not YouTube).
func (c *Catalog) ForHost(host string) (App, bool) {
	host = strings.ToLower(host)
	var best App
	bestLen := -1
	for _, a := range c.All() {
		for _, h := range a.Hosts {
			if host == h {
				return a, true
			}
			if strings.HasSuffix(host, "."+h) && len(h) > bestLen {
				best, bestLen = a, len(h)
			}
		}
	}
	return best, bestLen >= 0
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// PageZoom is how much to zoom this app's pages on the TV.
func (a App) PageZoom() float64 {
	switch {
	case a.Zoom >= 0.5 && a.Zoom <= 3:
		return a.Zoom
	case a.Kind == "leanback":
		return 1
	}
	return 1.25
}

// NativeSource is how a native app is had on one CPU.
type NativeSource struct {
	Flatpak string   `json:"flatpak,omitempty"`
	Command []string `json:"command,omitempty"`
}

// forArch applies the source for this CPU (and limits the app to the CPUs it lists).
func (a *App) forArch(arch string) {
	if len(a.PerArch) == 0 {
		return
	}
	a.Arch = a.Arch[:0]
	for k := range a.PerArch {
		a.Arch = append(a.Arch, k)
	}
	slices.Sort(a.Arch)
	if src, ok := a.PerArch[arch]; ok {
		a.Flatpak, a.Command = src.Flatpak, src.Command
	}
}

// RunsHere: the app is built for this CPU.
func (a App) RunsHere() bool { return len(a.Arch) == 0 || slices.Contains(a.Arch, runtime.GOARCH) }
