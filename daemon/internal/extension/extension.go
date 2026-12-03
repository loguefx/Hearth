// Package extension writes the Hearth Companion browser extension to disk for Chromium to load.
package extension

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed files/*
var files embed.FS

// Materialize writes the extension into dir with the daemon endpoint and key baked in.
func Materialize(dir, endpoint, key string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	ents, _ := files.ReadDir("files")
	for _, e := range ents {
		b, _ := files.ReadFile("files/" + e.Name())
		if err := os.WriteFile(filepath.Join(dir, e.Name()), b, 0o644); err != nil {
			return err
		}
	}
	cfg := fmt.Sprintf("const SB_ENDPOINT = %q;\nconst SB_KEY = %q;\n", endpoint, key)
	return os.WriteFile(filepath.Join(dir, "config.js"), []byte(cfg), 0o644)
}
