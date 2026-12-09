package api

// Install on this device: copy Hearth from the USB stick / SD card it runs from onto an
// internal drive, keeping everything. The copying is done as root by
// /usr/lib/hearth/install-to-disk (hearth-install@<drive>.service); this lists the drives
// it can go on, starts it and reports its progress.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const installScript = "/usr/lib/hearth/install-to-disk"

var installStatusFile = "/run/hearth-install/status.json"

type installDisk struct {
	Path      string   `json:"path"`
	Name      string   `json:"name"`  // e.g. "Samsung SSD 970 EVO"
	Size      int64    `json:"size"`  // bytes
	Kind      string   `json:"kind"`  // nvme | ssd | disk | usb | emmc
	Parts     []string `json:"parts"` // what's on it now (labels / file systems), so the person knows what they erase
	TooSmall  bool     `json:"tooSmall"`
	Removable bool     `json:"removable"`
}

type installStatus struct {
	State   string `json:"state"` // "" | running | done | failed
	Step    string `json:"step"`
	Percent int    `json:"percent"`
	Disk    string `json:"disk"`
	Error   string `json:"error"`
}

// lsblk -J output (the parts we use).
type lsblkDev struct {
	Name        string     `json:"name"`
	Path        string     `json:"path"`
	Size        int64      `json:"size"`
	Type        string     `json:"type"`
	Rm          bool       `json:"rm"`
	Rota        bool       `json:"rota"`
	Tran        string     `json:"tran"`
	Model       string     `json:"model"`
	Label       string     `json:"label"`
	FSType      string     `json:"fstype"`
	Mountpoints []string   `json:"mountpoints"`
	Children    []lsblkDev `json:"children"`
}

const installMinBytes = 16_000_000_000 // a 16 GB drive and up

// installDisks lists whole drives Hearth could be installed on: not the one it runs from,
// nothing on them in use. The script checks all of this again as root.
func installDisks(ctx context.Context) ([]installDisk, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "lsblk", "-J", "-b", "-o", "NAME,PATH,SIZE,TYPE,RM,ROTA,TRAN,MODEL,LABEL,FSTYPE,MOUNTPOINTS").Output()
	if err != nil {
		return nil, "", err
	}
	var j struct {
		Blockdevices []lsblkDev `json:"blockdevices"`
	}
	if err := json.Unmarshal(out, &j); err != nil {
		return nil, "", err
	}
	return pickInstallDisks(j.Blockdevices)
}

var diskNameRe = regexp.MustCompile(`^(sd[a-z]+|nvme[0-9]+n[0-9]+|mmcblk[0-9]+|vd[a-z]+|hd[a-z]+)$`)

func pickInstallDisks(devs []lsblkDev) ([]installDisk, string, error) {
	var list []installDisk
	source := ""
	for _, d := range devs {
		mounted := false
		var walk func(lsblkDev)
		var parts []string
		walk = func(x lsblkDev) {
			for _, m := range x.Mountpoints {
				if m != "" {
					mounted = true
					if m == "/" {
						source = d.Path
					}
				}
			}
			if x.Type == "part" {
				switch {
				case x.Label != "":
					parts = append(parts, x.Label)
				case x.FSType != "":
					parts = append(parts, x.FSType)
				}
			}
			for _, c := range x.Children {
				walk(c)
			}
		}
		walk(d)
		if d.Type != "disk" || !diskNameRe.MatchString(d.Name) || mounted {
			continue
		}
		kind := "disk"
		switch {
		case strings.HasPrefix(d.Name, "nvme"):
			kind = "nvme"
		case strings.HasPrefix(d.Name, "mmcblk"):
			kind = "emmc"
			if d.Rm {
				kind = "sd"
			}
		case d.Tran == "usb":
			kind = "usb"
		case !d.Rota:
			kind = "ssd"
		}
		name := strings.TrimSpace(d.Model)
		if name == "" {
			name = map[string]string{"nvme": "NVMe drive", "emmc": "Built-in storage (eMMC)", "sd": "SD card", "usb": "USB drive", "ssd": "SSD", "disk": "Hard drive"}[kind]
		}
		list = append(list, installDisk{Path: d.Path, Name: name, Size: d.Size, Kind: kind, Parts: parts,
			TooSmall: d.Size < installMinBytes, Removable: d.Rm || d.Tran == "usb"})
	}
	return list, source, nil
}

func readInstallStatus() installStatus {
	var st installStatus
	if b, err := os.ReadFile(installStatusFile); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

func (s *Server) installState(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"available": false, "status": readInstallStatus()}
	if s.Dev {
		out["reason"] = "Off in dev mode."
		writeJSON(w, out)
		return
	}
	if _, err := os.Stat(installScript); err != nil {
		out["reason"] = "This system can't install itself."
		writeJSON(w, out)
		return
	}
	disks, source, err := installDisks(r.Context())
	if err != nil {
		out["reason"] = "Couldn't list the drives: " + err.Error()
		writeJSON(w, out)
		return
	}
	out["available"] = true
	out["source"] = source
	out["disks"] = disks
	writeJSON(w, out)
}

// systemdEscapePath: /dev/nvme0n1 → dev-nvme0n1 (device names are plain, checked first).
func systemdEscapePath(p string) string {
	return strings.ReplaceAll(strings.TrimPrefix(filepath.Clean(p), "/"), "/", "-")
}

var devPathRe = regexp.MustCompile(`^/dev/[a-z]+[0-9a-z]*$`)

func (s *Server) installStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Disk    string `json:"disk"`
		Confirm string `json:"confirm"` // "erase"
	}
	if !readJSON(w, r, &req) {
		return
	}
	if s.Dev {
		jsonErr(w, http.StatusConflict, "installing is off in dev mode")
		return
	}
	if req.Confirm != "erase" || !devPathRe.MatchString(req.Disk) {
		jsonErr(w, http.StatusBadRequest, "pick a drive and confirm")
		return
	}
	if st := readInstallStatus(); st.State == "running" {
		jsonErr(w, http.StatusConflict, "Hearth is already being installed")
		return
	}
	disks, _, err := installDisks(r.Context())
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	found := false
	for _, d := range disks {
		if d.Path == req.Disk && !d.TooSmall {
			found = true
		}
	}
	if !found {
		jsonErr(w, http.StatusBadRequest, "that drive can't be used")
		return
	}
	unit := "hearth-install@" + systemdEscapePath(req.Disk) + ".service"
	if out, err := exec.Command("systemctl", "start", "--no-block", unit).CombinedOutput(); err != nil {
		jsonErr(w, http.StatusInternalServerError, strings.TrimSpace(string(out)))
		return
	}
	s.Log.Warn("installing on a drive", "disk", req.Disk)
	ok(w)
}
