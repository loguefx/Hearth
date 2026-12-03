// Package cec drives HDMI-CEC through the Linux kernel CEC framework (/dev/cecN) using cec-ctl.
//
// Works with: Raspberry Pi 4/5 (built-in), Pulse-Eight USB-CEC adapter (pulse8-cec driver),
// many Rockchip/Amlogic boards, and some Intel NUC / DP-to-HDMI adapters with CEC.
// Most desktop GPUs have no CEC wiring: those need a Pulse-Eight adapter.
package cec

import (
	"bufio"
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"hearth/internal/input"
)

type Status struct {
	Available bool   `json:"available"`
	Device    string `json:"device,omitempty"`
	Adapter   string `json:"adapter,omitempty"`
	PhysAddr  string `json:"physAddr,omitempty"`
	TVName    string `json:"tvName,omitempty"`
	KeySource string `json:"keySource,omitempty"` // "rc-input" | "monitor" | ""
	TVOn      *bool  `json:"tvOn,omitempty"`
	Message   string `json:"message"`
}

type Manager struct {
	log       *slog.Logger
	OnAction  func(action string) // remote button pressed on the TV remote
	OnStandby func()              // TV (or another device) broadcast standby
	OnWake    func()              // TV became active again / selected our input

	mu     sync.Mutex
	status Status
	cancel context.CancelFunc
}

func New(log *slog.Logger) *Manager {
	return &Manager{log: log.With("component", "cec"), status: Status{Message: "Not started"}}
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

func (m *Manager) setStatus(f func(*Status)) {
	m.mu.Lock()
	f(&m.status)
	m.mu.Unlock()
}

// Start (re)configures CEC. Pass device "" to auto-detect. Safe to call repeatedly.
func (m *Manager) Start(parent context.Context, device, osdName string) {
	m.Stop()
	ctx, cancel := context.WithCancel(parent)
	m.mu.Lock()
	m.cancel = cancel
	m.mu.Unlock()

	if _, err := exec.LookPath("cec-ctl"); err != nil {
		m.setStatus(func(s *Status) { *s = Status{Message: "cec-ctl not installed (package v4l-utils)."} })
		return
	}
	if device == "" {
		devs, _ := filepath.Glob("/dev/cec*")
		if len(devs) == 0 {
			m.setStatus(func(s *Status) {
				*s = Status{Message: "No CEC adapter found. Raspberry Pi has one built in; most PCs need a Pulse-Eight USB-CEC adapter."}
			})
			return
		}
		device = devs[0]
	}

	// Register as a playback device with our TV name (CEC limits OSD names to 14 chars).
	name := osdName
	if len(name) > 14 {
		name = name[:14]
	}
	if out, err := m.run(ctx, device, "--playback", "--osd-name", name); err != nil {
		m.setStatus(func(s *Status) {
			*s = Status{Device: device, Message: "Could not configure CEC: " + firstLine(out, err)}
		})
		return
	}
	info, _ := m.run(ctx, device)
	st := Status{Available: true, Device: device, Adapter: field(info, "Adapter Name"), PhysAddr: field(info, "Physical Address")}
	if st.PhysAddr == "f.f.f.f" {
		st.Message = "CEC adapter found, but no TV is connected (or the TV has CEC turned off)."
	} else {
		st.Message = "Connected"
	}

	// Prefer the kernel's remote-control input device: grab it so keys act exactly once.
	if ev, ok := input.FindEventDevice(st.Adapter); ok && st.Adapter != "" {
		st.KeySource = "rc-input"
		go func() {
			err := input.ReadKeys(ctx, ev, func(code int) {
				if a := input.ActionForEvdev(code); a != "" && m.OnAction != nil {
					m.OnAction(a)
				}
			})
			if err != nil && ctx.Err() == nil {
				m.log.Warn("rc input stopped", "err", err)
			}
		}()
	} else {
		st.KeySource = "monitor"
	}
	m.setStatus(func(s *Status) { *s = st })
	go m.monitor(ctx, device, st.KeySource == "monitor")
	go m.queryTV(ctx, device)
	m.log.Info("cec ready", "device", device, "adapter", st.Adapter, "phys", st.PhysAddr, "keys", st.KeySource)
}

func (m *Manager) Stop() {
	m.mu.Lock()
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.mu.Unlock()
}

var (
	reUICmd   = regexp.MustCompile(`ui-cmd: [^(]*\(0x([0-9a-f]+)\)`)
	reMsgName = regexp.MustCompile(`: ([A-Z_]+) \(0x[0-9a-f]+\)`)
	rePower   = regexp.MustCompile(`pwr-state: (\w+)`)
	reOSD     = regexp.MustCompile(`name: (.+)`)
)

// monitor follows CEC traffic for standby/wake (and remote keys when there is no rc input device).
// Monitoring needs CAP_NET_ADMIN; the system service runs with it.
func (m *Manager) monitor(ctx context.Context, device string, keys bool) {
	for ctx.Err() == nil {
		cmd := exec.CommandContext(ctx, "cec-ctl", "-d", device, "-m")
		out, err := cmd.StdoutPipe()
		if err != nil {
			return
		}
		if err := cmd.Start(); err != nil {
			m.log.Warn("cec monitor", "err", err)
			return
		}
		sc := bufio.NewScanner(out)
		var last string
		for sc.Scan() {
			line := sc.Text()
			if mm := reMsgName.FindStringSubmatch(line); mm != nil && strings.Contains(line, "Received") {
				last = mm[1]
				switch last {
				case "STANDBY":
					m.setTV(false)
					if m.OnStandby != nil {
						m.OnStandby()
					}
				case "SET_STREAM_PATH", "ROUTING_CHANGE":
					m.setTV(true)
				}
				continue
			}
			if last == "USER_CONTROL_PRESSED" && keys {
				if mm := reUICmd.FindStringSubmatch(line); mm != nil {
					code, _ := strconv.ParseInt(mm[1], 16, 32)
					if a := input.ActionForCEC(int(code)); a != "" && m.OnAction != nil {
						m.OnAction(a)
					}
				}
			}
			if last == "REPORT_POWER_STATUS" {
				if mm := rePower.FindStringSubmatch(line); mm != nil {
					on := mm[1] == "on" || strings.Contains(mm[1], "to-on")
					m.setTV(on)
				}
			}
		}
		_ = cmd.Wait()
		if ctx.Err() == nil {
			time.Sleep(3 * time.Second)
		}
	}
}

func (m *Manager) setTV(on bool) {
	var was *bool
	m.mu.Lock()
	was = m.status.TVOn
	m.status.TVOn = &on
	m.mu.Unlock()
	if on && was != nil && !*was && m.OnWake != nil {
		m.OnWake()
	}
}

func (m *Manager) queryTV(ctx context.Context, device string) {
	out, err := m.run(ctx, device, "--to", "0", "--give-osd-name")
	if err == nil {
		if mm := reOSD.FindStringSubmatch(out); mm != nil {
			name := strings.Trim(strings.TrimSpace(mm[1]), `"`)
			m.setStatus(func(s *Status) { s.TVName = name })
		}
	}
	_, _ = m.run(ctx, device, "--to", "0", "--give-device-power-status")
}

// --- actions -----------------------------------------------------------------

// WakeTV turns the TV on and, if switchInput, makes Hearth the active input.
func (m *Manager) WakeTV(switchInput bool) error {
	st := m.Status()
	if !st.Available {
		return fmt.Errorf("CEC not available")
	}
	if _, err := m.run(context.Background(), st.Device, "--to", "0", "--image-view-on"); err != nil {
		return err
	}
	if switchInput && st.PhysAddr != "" && st.PhysAddr != "f.f.f.f" {
		_, err := m.run(context.Background(), st.Device, "--to", "15", "--active-source", "phys-addr="+st.PhysAddr)
		return err
	}
	return nil
}

func (m *Manager) StandbyTV() error {
	st := m.Status()
	if !st.Available {
		return fmt.Errorf("CEC not available")
	}
	_, err := m.run(context.Background(), st.Device, "--to", "0", "--standby")
	return err
}

// Volume sends volup/voldown/mute to the audio system (receiver/soundbar), falling back to the TV.
func (m *Manager) Volume(action string) error {
	st := m.Status()
	if !st.Available {
		return fmt.Errorf("CEC not available")
	}
	cmd := map[string]string{"volup": "volume-up", "voldown": "volume-down", "mute": "mute"}[action]
	if cmd == "" {
		return fmt.Errorf("unknown volume action %q", action)
	}
	for _, to := range []string{"5", "0"} {
		if _, err := m.run(context.Background(), st.Device, "--to", to, "--user-control-pressed", "ui-cmd="+cmd); err == nil {
			_, _ = m.run(context.Background(), st.Device, "--to", to, "--user-control-released")
			return nil
		}
	}
	return fmt.Errorf("no device accepted the volume command")
}

func (m *Manager) run(ctx context.Context, device string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "cec-ctl", append([]string{"-d", device}, args...)...).CombinedOutput()
	return string(out), err
}

func field(out, name string) string {
	re := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(name) + `\s*:\s*(.+)$`)
	if mm := re.FindStringSubmatch(out); mm != nil {
		return strings.TrimSpace(mm[1])
	}
	return ""
}

func firstLine(out string, err error) string {
	out = strings.TrimSpace(out)
	if out == "" {
		return err.Error()
	}
	if i := strings.IndexByte(out, '\n'); i > 0 {
		out = out[:i]
	}
	return out
}
