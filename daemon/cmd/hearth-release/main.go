// hearth-release creates the update signing key and signs release manifests.
//
//	hearth-release keygen -out keys
//	    writes keys/update.key (SECRET — never commit) and keys/update.pub (commit this)
//
//	hearth-release sign -key keys/update.key -version 0.2.0 -channel stable \
//	    -base https://github.com/loguefx/Hearth/releases/download/v0.2.0 -notes "What changed" \
//	    linux/amd64=build/hearthd-amd64 linux/arm64=build/hearthd-arm64 > build/stable.json
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"hearth/internal/update"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: hearth-release keygen|sign [flags]")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "keygen":
		err = keygen(os.Args[2:])
	case "sign":
		err = sign(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "hearth-release:", err)
		os.Exit(1)
	}
}

func keygen(args []string) error {
	fs := flag.NewFlagSet("keygen", flag.ExitOnError)
	out := fs.String("out", "keys", "directory for update.key and update.pub")
	_ = fs.Parse(args)
	keyPath := filepath.Join(*out, "update.key")
	if _, err := os.Stat(keyPath); err == nil {
		return fmt.Errorf("%s already exists; refusing to overwrite (devices trust it)", keyPath)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*out, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(keyPath, []byte(base64.StdEncoding.EncodeToString(priv)+"\n"), 0o600); err != nil {
		return err
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	if err := os.WriteFile(filepath.Join(*out, "update.pub"), []byte(pubB64+"\n"), 0o644); err != nil {
		return err
	}
	fmt.Printf("public key: %s\nprivate key: %s (keep secret, back it up)\n", pubB64, keyPath)
	return nil
}

func sign(args []string) error {
	fs := flag.NewFlagSet("sign", flag.ExitOnError)
	keyFile := fs.String("key", "keys/update.key", "private key file (or set HEARTH_UPDATE_KEY)")
	version := fs.String("version", "", "release version, e.g. 0.2.0")
	channel := fs.String("channel", "stable", "stable | beta")
	base := fs.String("base", "", "URL folder where the binaries will be downloadable")
	notes := fs.String("notes", "", "release notes shown on the TV")
	_ = fs.Parse(args)
	if *version == "" || *base == "" || fs.NArg() == 0 {
		return fmt.Errorf("need -version, -base and at least one platform=file")
	}
	keyB64 := os.Getenv("HEARTH_UPDATE_KEY")
	if keyB64 == "" {
		b, err := os.ReadFile(*keyFile)
		if err != nil {
			return err
		}
		keyB64 = string(b)
	}
	priv, err := base64.StdEncoding.DecodeString(strings.TrimSpace(keyB64))
	if err != nil || len(priv) != ed25519.PrivateKeySize {
		return fmt.Errorf("invalid private key")
	}
	rel := update.Release{
		Version: strings.TrimPrefix(*version, "v"), Channel: *channel, Notes: *notes,
		Published: time.Now().UTC(), Assets: map[string]update.Asset{},
	}
	for _, arg := range fs.Args() {
		plat, file, ok := strings.Cut(arg, "=")
		if !ok {
			return fmt.Errorf("expected platform=file, got %q", arg)
		}
		sum, size, err := hashFile(file)
		if err != nil {
			return err
		}
		rel.Assets[plat] = update.Asset{URL: strings.TrimRight(*base, "/") + "/" + filepath.Base(file), SHA256: sum, Size: size}
	}
	payload, _ := json.Marshal(rel)
	out := update.Signed{
		Payload:   base64.StdEncoding.EncodeToString(payload),
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(ed25519.PrivateKey(priv), payload)),
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}
