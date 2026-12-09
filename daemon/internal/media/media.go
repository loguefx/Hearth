// Package media lists local video files under the configured media folders.
package media

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

var videoExt = map[string]bool{
	".mkv": true, ".mp4": true, ".m4v": true, ".avi": true, ".mov": true, ".webm": true,
	".ts": true, ".m2ts": true, ".wmv": true, ".flv": true, ".mpg": true, ".mpeg": true,
}

type Entry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Dir  bool   `json:"dir"`
	Size int64  `json:"size,omitempty"`
}

// NetDir is where network folders are mounted (/media/hearth-net/<id>).
const NetDir = "/media/hearth-net"

// Roots returns the media folders that exist, mounted network folders (extra, already
// named), plus mounted USB drives under /media and /run/media.
func Roots(configured []string, extra ...Entry) []Entry {
	var out []Entry
	seen := map[string]bool{}
	add := func(p, name string) {
		if seen[p] {
			return
		}
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			seen[p] = true
			out = append(out, Entry{Name: name, Path: p, Dir: true})
		}
	}
	for _, p := range configured {
		add(filepath.Clean(p), filepath.Base(p))
	}
	for _, e := range extra {
		add(e.Path, e.Name)
	}
	for _, base := range []string{"/media", "/run/media"} {
		drives, _ := filepath.Glob(filepath.Join(base, "*", "*"))
		more, _ := filepath.Glob(filepath.Join(base, "*"))
		for _, d := range append(more, drives...) {
			if d == NetDir || strings.HasPrefix(d, NetDir+"/") {
				continue // network folders are listed by name above, when mounted
			}
			add(d, "USB · "+filepath.Base(d))
		}
	}
	return out
}

// Allowed reports whether path is inside one of the roots (prevents browsing the whole disk).
func Allowed(roots []Entry, path string) bool {
	path = filepath.Clean(path)
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	for _, r := range roots {
		rr, err := filepath.EvalSymlinks(r.Path)
		if err != nil {
			continue
		}
		if real == rr || strings.HasPrefix(real, rr+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func List(roots []Entry, dir string) ([]Entry, error) {
	if !Allowed(roots, dir) {
		return nil, fmt.Errorf("not a media folder")
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, d := range des {
		if strings.HasPrefix(d.Name(), ".") {
			continue
		}
		p := filepath.Join(dir, d.Name())
		if d.IsDir() {
			out = append(out, Entry{Name: d.Name(), Path: p, Dir: true})
		} else if videoExt[strings.ToLower(filepath.Ext(d.Name()))] {
			info, _ := d.Info()
			var size int64
			if info != nil {
				size = info.Size()
			}
			out = append(out, Entry{Name: strings.TrimSuffix(d.Name(), filepath.Ext(d.Name())), Path: p, Size: size})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

func IsVideo(path string) bool { return videoExt[strings.ToLower(filepath.Ext(path))] }
