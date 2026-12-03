// Package clock reads and sets the device's time zone. The TV interface's clock follows
// the system zone (Chromium watches /etc/localtime), so setting it here is enough.
package clock

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

const zoneinfo = "/usr/share/zoneinfo"

// Zone returns the system time zone, e.g. "America/Los_Angeles" ("UTC" if unknown).
func Zone() string {
	target, err := os.Readlink("/etc/localtime")
	if err != nil {
		return "UTC"
	}
	return zoneFromLink(target)
}

func zoneFromLink(target string) string {
	if i := strings.Index(target, "zoneinfo/"); i >= 0 {
		z := target[i+len("zoneinfo/"):]
		z = strings.TrimPrefix(z, "posix/")
		if z != "" {
			return z
		}
	}
	return "UTC"
}

// Unset reports whether nobody has picked a zone yet (images ship on UTC).
func Unset() bool {
	switch Zone() {
	case "UTC", "Etc/UTC", "Etc/Universal", "Universal", "Zulu", "Etc/Zulu":
		return true
	}
	return false
}

// Zones lists the selectable zones (one per region of the world, from tzdata's
// zone1970.tab), sorted, plus UTC.
func Zones() []string {
	f, err := os.Open(filepath.Join(zoneinfo, "zone1970.tab"))
	if err != nil {
		return []string{"UTC"}
	}
	defer f.Close()
	return parseZoneTab(f)
}

func parseZoneTab(r io.Reader) []string {
	zones := []string{"UTC"}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || line[0] == '#' {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) >= 3 && strings.Contains(cols[2], "/") {
			zones = append(zones, cols[2])
		}
	}
	slices.Sort(zones[1:])
	return slices.Compact(zones)
}

// Valid reports whether zone is one of Zones().
func Valid(zone string) bool { return slices.Contains(Zones(), zone) }

// Set changes the system time zone (systemd-timedated; allowed for the hearth user by polkit).
func Set(zone string) error {
	if !Valid(zone) {
		return fmt.Errorf("unknown time zone %q", zone)
	}
	out, err := exec.Command("timedatectl", "set-timezone", zone).CombinedOutput()
	if err != nil {
		return fmt.Errorf("set time zone: %s", strings.TrimSpace(string(out)))
	}
	return nil
}
