// Package sysinfo describes the hardware for Settings → About.
package sysinfo

import (
	"bufio"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

type Info struct {
	Model     string   `json:"model"`
	CPU       string   `json:"cpu"`
	Cores     int      `json:"cores"`
	MemoryMB  int      `json:"memoryMB"`
	Arch      string   `json:"arch"`
	Kernel    string   `json:"kernel"`
	HWDecode  []string `json:"hwDecode"`
	Tier      int      `json:"tier"` // 1..3 stars
	TierNote  string   `json:"tierNote"`
	Addresses []string `json:"addresses"`
	Hostname  string   `json:"hostname"`
}

func Get() Info {
	in := Info{Arch: runtime.GOARCH, Cores: runtime.NumCPU()}
	in.Hostname, _ = os.Hostname()
	if b, err := os.ReadFile("/proc/device-tree/model"); err == nil {
		in.Model = strings.TrimRight(string(b), "\x00\n")
	} else if b, err := os.ReadFile("/sys/class/dmi/id/product_name"); err == nil {
		vendor, _ := os.ReadFile("/sys/class/dmi/id/sys_vendor")
		in.Model = strings.TrimSpace(strings.TrimSpace(string(vendor)) + " " + strings.TrimSpace(string(b)))
	}
	if f, err := os.Open("/proc/cpuinfo"); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			k, v, ok := strings.Cut(sc.Text(), ":")
			k = strings.TrimSpace(k)
			if ok && (k == "model name" || k == "Model") && in.CPU == "" {
				in.CPU = strings.TrimSpace(v)
			}
		}
		f.Close()
	}
	if f, err := os.Open("/proc/meminfo"); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			if fs := strings.Fields(sc.Text()); len(fs) >= 2 && fs[0] == "MemTotal:" {
				kb, _ := strconv.Atoi(fs[1])
				in.MemoryMB = kb / 1024
			}
		}
		f.Close()
	}
	if b, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		in.Kernel = strings.TrimSpace(string(b))
	}
	in.HWDecode = hwDecode(in.Model)
	in.Tier, in.TierNote = tier(in)
	if ifs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range ifs {
			if ipn, ok := a.(*net.IPNet); ok && !ipn.IP.IsLoopback() && ipn.IP.To4() != nil {
				in.Addresses = append(in.Addresses, ipn.IP.String())
			}
		}
	}
	return in
}

func hwDecode(model string) []string {
	switch {
	case strings.Contains(model, "Raspberry Pi 5"):
		return []string{"HEVC (H.265) up to 4K60"}
	case strings.Contains(model, "Raspberry Pi 4"), strings.Contains(model, "Raspberry Pi 400"):
		return []string{"H.264 up to 1080p", "HEVC (H.265) up to 4K60"}
	case strings.Contains(model, "Raspberry Pi 3"), strings.Contains(model, "Raspberry Pi Zero 2"):
		return []string{"H.264 up to 1080p"}
	}
	out, err := exec.Command("vainfo").CombinedOutput()
	if err != nil {
		return nil
	}
	codecs := []struct{ key, label string }{
		{"VAProfileH264", "H.264"}, {"VAProfileHEVCMain10", "HEVC 10-bit (HDR)"}, {"VAProfileHEVCMain ", "HEVC"},
		{"VAProfileVP9", "VP9"}, {"VAProfileAV1", "AV1"},
	}
	var res []string
	s := string(out)
	for _, c := range codecs {
		if strings.Contains(s, c.key) && strings.Contains(s, "VAEntrypointVLD") {
			res = append(res, c.label)
		}
	}
	return res
}

func tier(in Info) (int, string) {
	switch {
	case strings.Contains(in.Model, "Raspberry Pi 4"), strings.Contains(in.Model, "Raspberry Pi 5"), strings.Contains(in.Model, "Raspberry Pi 400"):
		return 2, "4K HEVC from Jellyfin, 1080p for everything else"
	case strings.Contains(in.Model, "Raspberry Pi 3"), strings.Contains(in.Model, "Raspberry Pi Zero 2"):
		return 1, "1080p everywhere; one app kept in the background; lighter animations"
	case in.Arch == "amd64" && in.Cores >= 4 && len(in.HWDecode) >= 3:
		return 3, "Smooth 4K HDR, everything instant"
	case in.MemoryMB > 0 && in.MemoryMB < 1800:
		return 1, "1080p; one app kept in the background; lighter animations"
	}
	return 2, "1080p and 4K where the hardware can decode it"
}

// LowMemory is true on devices with about 1 GB of RAM (Pi 3 and similar).
func (in Info) LowMemory() bool { return in.MemoryMB > 0 && in.MemoryMB < 1800 }
