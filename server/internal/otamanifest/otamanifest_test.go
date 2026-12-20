package otamanifest

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testKey(t *testing.T) (ed25519.PrivateKey, ed25519.PublicKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return priv, pub
}

func signedManifest(t *testing.T, priv ed25519.PrivateKey, image []byte) Manifest {
	t.Helper()
	m, err := Sign(Manifest{
		Schema:   Schema,
		Hardware: "sticky",
		Family:   "idf",
		Version:  "0.3.0",
		SHA256:   SHA256Hex(image),
	}, priv)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestManifestSignParseVerify(t *testing.T) {
	priv, pub := testKey(t)
	image := []byte("firmware image bytes")
	m := signedManifest(t, priv, image)

	if m.KeyID != KeyID(pub) || len(m.KeyID) != 16 || len(m.Signature) != 128 {
		t.Fatalf("signed manifest: %+v", m)
	}
	text := string(Format(m))
	wantCanonical := "paperboy-ota-v1\n" +
		"schema: 1\n" +
		"hardware: sticky\n" +
		"family: idf\n" +
		"version: 0.3.0\n" +
		"sha256: " + SHA256Hex(image) + "\n" +
		"key_id: " + m.KeyID + "\n"
	if string(Canonical(m)) != wantCanonical {
		t.Fatalf("canonical bytes:\n%s\nwant:\n%s", Canonical(m), wantCanonical)
	}
	if text != wantCanonical+"signature: "+m.Signature+"\n" {
		t.Fatalf("manifest text:\n%s", text)
	}
	parsed, err := Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	if parsed != m {
		t.Fatalf("parsed %+v, want %+v", parsed, m)
	}
	if err := Verify(parsed, map[string]ed25519.PublicKey{m.KeyID: pub}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateForImage(parsed, "sticky", "idf", "0.3.0", image); err != nil {
		t.Fatal(err)
	}
}

func TestManifestRejectsTampering(t *testing.T) {
	priv, pub := testKey(t)
	image := []byte("firmware image bytes")
	m := signedManifest(t, priv, image)
	trusted := map[string]ed25519.PublicKey{m.KeyID: pub}

	cases := []struct {
		name   string
		change func(*Manifest)
	}{
		{"hardware", func(m *Manifest) { m.Hardware = "e1001" }},
		{"family", func(m *Manifest) { m.Family = "esphome" }},
		{"version", func(m *Manifest) { m.Version = "0.4.0" }},
		{"sha256", func(m *Manifest) { m.SHA256 = SHA256Hex([]byte("other image")) }},
		{"key_id", func(m *Manifest) { m.KeyID = strings.Repeat("0", 16) }},
		{"signature", func(m *Manifest) {
			// Flip one hex digit of the signature.
			last := m.Signature[len(m.Signature)-1]
			repl := byte('0')
			if last == '0' {
				repl = '1'
			}
			m.Signature = m.Signature[:len(m.Signature)-1] + string(repl)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			changed := m
			tc.change(&changed)
			if err := Verify(changed, trusted); err == nil {
				t.Fatalf("%s tampering must fail verification", tc.name)
			}
		})
	}
	if err := ValidateForImage(m, "sticky", "idf", "0.3.0", []byte("changed image")); err == nil {
		t.Fatal("changed image must fail the SHA-256 check")
	}
}

func TestManifestKeyRotationAndRevocation(t *testing.T) {
	oldPriv, oldPub := testKey(t)
	newPriv, newPub := testKey(t)
	image := []byte("firmware image bytes")
	oldManifest := signedManifest(t, oldPriv, image)
	newManifest := signedManifest(t, newPriv, image)
	if oldManifest.KeyID == newManifest.KeyID {
		t.Fatal("two keys must have different ids")
	}

	// Rotation: both keys trusted accepts old and new.
	both := map[string]ed25519.PublicKey{oldManifest.KeyID: oldPub, newManifest.KeyID: newPub}
	if err := Verify(oldManifest, both); err != nil {
		t.Fatal(err)
	}
	if err := Verify(newManifest, both); err != nil {
		t.Fatal(err)
	}
	// Revocation: dropping the old key rejects the old manifest while the new
	// manifest still verifies.
	revoked := map[string]ed25519.PublicKey{newManifest.KeyID: newPub}
	if err := Verify(oldManifest, revoked); err == nil || !strings.Contains(err.Error(), "revoked") {
		t.Fatalf("revoked key must be rejected: %v", err)
	}
	if err := Verify(newManifest, revoked); err != nil {
		t.Fatal(err)
	}
	// A trusted map entry whose public key does not match its key id is
	// refused.
	wrong := map[string]ed25519.PublicKey{oldManifest.KeyID: newPub}
	if err := Verify(oldManifest, wrong); err == nil {
		t.Fatal("a mismatched key id must fail")
	}
}

func TestManifestParseStrict(t *testing.T) {
	priv, _ := testKey(t)
	valid := string(Format(signedManifest(t, priv, []byte("image"))))
	lines := strings.Split(strings.TrimSuffix(valid, "\n"), "\n")
	replaceLine := func(i int, text string) string {
		copy := append([]string(nil), lines...)
		copy[i] = text
		return strings.Join(copy, "\n") + "\n"
	}
	cases := map[string]string{
		"no trailing newline": strings.TrimSuffix(valid, "\n"),
		"CRLF":                strings.ReplaceAll(valid, "\n", "\r\n"),
		"extra line":          valid + "extra: 1\n",
		"blank line":          valid + "\n",
		"wrong header":        replaceLine(0, "paperboy-ota-v2"),
		"wrong field order":   replaceLine(1, "hardware: sticky"),
		"schema 2":            replaceLine(1, "schema: 2"),
		"unknown field":       replaceLine(2, "board: sticky"),
		"short signature":     strings.TrimSuffix(valid, "\n")[:len(strings.TrimSuffix(valid, "\n"))-1] + "\n",
		"empty hardware":      replaceLine(2, "hardware: "),
	}
	for name, text := range cases {
		if _, err := Parse([]byte(text)); err == nil {
			t.Fatalf("%s must be rejected", name)
		}
	}
	// Uppercase hex is not canonical.
	idx := strings.Index(valid, "sha256: ") + len("sha256: ")
	upper := valid[:idx] + strings.ToUpper(valid[idx:idx+64]) + valid[idx+64:]
	if _, err := Parse([]byte(upper)); err == nil {
		t.Fatal("uppercase sha256 must be rejected")
	}
	if _, err := Parse(bytes.Repeat([]byte("x"), MaxSize+1)); err == nil {
		t.Fatal("oversized manifest must be rejected")
	}
}

func TestReadFileBoundsManifest(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest")
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), MaxSize), 0o644); err != nil {
		t.Fatal(err)
	}
	if data, err := ReadFile(path); err != nil || len(data) != MaxSize {
		t.Fatalf("MaxSize file: %d %v", len(data), err)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), MaxSize+1), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadFile(path); err == nil || !strings.Contains(err.Error(), "larger") {
		t.Fatalf("oversized file must fail: %v", err)
	}
}

func TestManifestShapeMatchesNameAndVersionRules(t *testing.T) {
	priv, _ := testKey(t)
	valid := signedManifest(t, priv, []byte("image"))
	accept := []struct {
		name   string
		change func(*Manifest)
	}{
		{"version rc", func(m *Manifest) { m.Version = "1.4.0-rc.1" }},
		{"version prerelease with hyphen", func(m *Manifest) { m.Version = "1.4.0-idf-rc.1" }},
		{"version prerelease with inner hyphen", func(m *Manifest) { m.Version = "1.4.0-rc-1" }},
		{"version double hyphen", func(m *Manifest) { m.Version = "1.4.0--" }},
		{"version prerelease max length", func(m *Manifest) { m.Version = "1.0.0-" + strings.Repeat("a", 32) }},
		{"version short", func(m *Manifest) { m.Version = "1" }},
		{"hardware hyphen", func(m *Manifest) { m.Hardware = "e-paper-2" }},
	}
	for _, tc := range accept {
		m := valid
		tc.change(&m)
		if err := ValidateShape(m); err != nil {
			t.Fatalf("%s must be accepted: %v", tc.name, err)
		}
	}
	reject := []struct {
		name   string
		change func(*Manifest)
	}{
		{"uppercase hardware", func(m *Manifest) { m.Hardware = "Sticky" }},
		{"hardware underscore", func(m *Manifest) { m.Hardware = "sticky_1" }},
		{"hardware too long", func(m *Manifest) { m.Hardware = strings.Repeat("a", 41) }},
		{"version v prefix", func(m *Manifest) { m.Version = "v0.3.0" }},
		{"version empty prerelease", func(m *Manifest) { m.Version = "0.3.0-" }},
		{"version empty part", func(m *Manifest) { m.Version = "1..2" }},
		{"version part too long", func(m *Manifest) { m.Version = "1234567890.1" }},
		{"version prerelease too long", func(m *Manifest) { m.Version = "1.0.0-" + strings.Repeat("a", 33) }},
		{"version bad character", func(m *Manifest) { m.Version = "1.0.0-rc_1" }},
	}
	for _, tc := range reject {
		m := valid
		tc.change(&m)
		if err := ValidateShape(m); err == nil {
			t.Fatalf("%s must be rejected", tc.name)
		}
	}
}

func TestManifestValidateForImage(t *testing.T) {
	priv, _ := testKey(t)
	image := []byte("image")
	m := signedManifest(t, priv, image)
	for _, tc := range []struct {
		hardware, family, version string
	}{
		{"e1001", "idf", "0.3.0"},
		{"sticky", "esphome", "0.3.0"},
		{"sticky", "idf", "0.4.0"},
	} {
		if err := ValidateForImage(m, tc.hardware, tc.family, tc.version, image); err == nil {
			t.Fatalf("mismatch %+v must fail", tc)
		}
	}
}
