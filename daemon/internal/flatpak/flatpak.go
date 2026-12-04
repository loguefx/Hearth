// Package flatpak installs TV apps that exist as Linux apps on Flathub (Plex HTPC,
// Moonlight), for the hearth user only (no root), when they're installed from the Store.
package flatpak

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

const flathub = "https://dl.flathub.org/repo/flathub.flatpakrepo"

// Available: flatpak is on this system (it is on the device images).
func Available() bool {
	_, err := exec.LookPath("flatpak")
	return err == nil
}

func run(ctx context.Context, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "flatpak", args...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if i := strings.LastIndex(msg, "\n"); i >= 0 {
			msg = msg[i+1:]
		}
		return string(out), fmt.Errorf("%s", strings.TrimPrefix(msg, "error: "))
	}
	return string(out), nil
}

// Installed reports whether ref (e.g. "tv.plex.PlexHTPC") is installed.
func Installed(ctx context.Context, ref string) bool {
	_, err := run(ctx, "info", "--user", ref)
	return err == nil
}

// Install downloads ref from Flathub (adding Flathub first if needed).
func Install(ctx context.Context, ref string) error {
	if _, err := run(ctx, "remote-add", "--user", "--if-not-exists", "flathub", flathub); err != nil {
		return fmt.Errorf("couldn't add Flathub: %w", err)
	}
	_, err := run(ctx, "install", "--user", "--noninteractive", "-y", "flathub", ref)
	return err
}

// Uninstall removes ref and the runtimes nothing else uses any more.
func Uninstall(ctx context.Context, ref string) error {
	_, err := run(ctx, "uninstall", "--user", "--noninteractive", "-y", ref)
	_, _ = run(ctx, "uninstall", "--user", "--noninteractive", "-y", "--unused")
	return err
}

// Command runs ref.
func Command(ref string) []string { return []string{"flatpak", "run", ref} }
