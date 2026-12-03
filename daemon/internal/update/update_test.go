package update

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"testing"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"0.2.0", "0.1.0", true},
		{"v0.1.1", "0.1.0", true},
		{"0.1.0", "0.1.0-dev", true},
		{"0.1.0-dev", "0.1.0", false},
		{"0.1.0", "0.1.0", false},
		{"0.10.0", "0.9.9", true},
		{"1.0.0", "0.99.99", true},
		{"0.1.0-beta.2", "0.1.0-beta.1", true},
	}
	for _, c := range cases {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestVerify(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	payload, _ := json.Marshal(Release{Version: "0.2.0", Assets: map[string]Asset{"linux/arm64": {URL: "https://x/y", SHA256: "ab"}}})
	sm := Signed{
		Payload:   base64.StdEncoding.EncodeToString(payload),
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, payload)),
	}
	rel, err := Verify(sm, pubB64)
	if err != nil || rel.Version != "0.2.0" {
		t.Fatalf("valid manifest rejected: %v", err)
	}

	tampered, _ := json.Marshal(Release{Version: "9.9.9"})
	sm.Payload = base64.StdEncoding.EncodeToString(tampered)
	if _, err := Verify(sm, pubB64); err == nil {
		t.Fatal("tampered manifest accepted")
	}

	otherPub, _, _ := ed25519.GenerateKey(nil)
	sm.Payload = base64.StdEncoding.EncodeToString(payload)
	if _, err := Verify(sm, base64.StdEncoding.EncodeToString(otherPub)); err == nil {
		t.Fatal("manifest signed by another key accepted")
	}
}
