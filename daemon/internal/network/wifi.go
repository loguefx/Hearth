// Package network does Wi-Fi setup through NetworkManager (nmcli).
package network

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Network struct {
	SSID     string `json:"ssid"`
	Signal   int    `json:"signal"` // 0-100
	Secure   bool   `json:"secure"`
	Security string `json:"security,omitempty"`
	Active   bool   `json:"active"`
}

type Status struct {
	Available bool   `json:"available"` // NetworkManager present with a Wi-Fi device
	Connected string `json:"connected,omitempty"`
	Ethernet  bool   `json:"ethernet"`
	Message   string `json:"message,omitempty"`
}

func nmcli(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "nmcli", args...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return "", errors.New(cleanErr(msg))
	}
	return string(out), nil
}

func cleanErr(msg string) string {
	msg = strings.TrimPrefix(msg, "Error: ")
	switch {
	case strings.Contains(msg, "Secrets were required"), strings.Contains(msg, "802-11-wireless-security.psk"):
		return "Wrong password"
	case strings.Contains(msg, "No network with SSID"):
		return "That network is out of range"
	}
	return msg
}

// splitTerse splits one line of `nmcli -t` output, honouring \: and \\ escapes.
func splitTerse(line string) []string {
	var parts []string
	var cur strings.Builder
	for i := 0; i < len(line); i++ {
		c := line[i]
		if c == '\\' && i+1 < len(line) {
			cur.WriteByte(line[i+1])
			i++
			continue
		}
		if c == ':' {
			parts = append(parts, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteByte(c)
	}
	return append(parts, cur.String())
}

func GetStatus(ctx context.Context) Status {
	if _, err := exec.LookPath("nmcli"); err != nil {
		return Status{Message: "NetworkManager isn't installed on this system."}
	}
	out, err := nmcli(ctx, "-t", "-f", "TYPE,STATE,CONNECTION", "device")
	if err != nil {
		return Status{Message: err.Error()}
	}
	var st Status
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		f := splitTerse(line)
		if len(f) < 3 {
			continue
		}
		switch f[0] {
		case "wifi":
			st.Available = true
			if f[1] == "connected" {
				st.Connected = f[2]
			}
		case "ethernet":
			if f[1] == "connected" {
				st.Ethernet = true
			}
		}
	}
	if !st.Available {
		st.Message = "No Wi-Fi adapter found."
	}
	return st
}

// Scan lists nearby networks, strongest first, one entry per name.
func Scan(ctx context.Context) ([]Network, error) {
	out, err := nmcli(ctx, "-t", "-f", "IN-USE,SSID,SIGNAL,SECURITY", "device", "wifi", "list", "--rescan", "yes")
	if err != nil {
		return nil, err
	}
	best := map[string]Network{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		f := splitTerse(line)
		if len(f) < 4 || f[1] == "" {
			continue
		}
		sig, _ := strconv.Atoi(f[2])
		n := Network{SSID: f[1], Signal: sig, Security: f[3], Secure: f[3] != "" && f[3] != "--", Active: f[0] == "*"}
		if old, ok := best[n.SSID]; !ok || n.Signal > old.Signal || n.Active {
			n.Active = n.Active || old.Active
			best[n.SSID] = n
		}
	}
	list := make([]Network, 0, len(best))
	for _, n := range best {
		list = append(list, n)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Active != list[j].Active {
			return list[i].Active
		}
		return list[i].Signal > list[j].Signal
	})
	remember(list)
	return list, nil
}

func Connect(ctx context.Context, ssid, password string) error {
	if ssid == "" || len(ssid) > 64 {
		return fmt.Errorf("invalid network name")
	}
	args := []string{"device", "wifi", "connect", ssid}
	if password != "" {
		args = append(args, "password", password)
	}
	_, err := nmcli(ctx, args...)
	return err
}
