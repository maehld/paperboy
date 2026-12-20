package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maehld/paperboy/server/internal/otamanifest"
)

func TestVerifyRequiresPublicKey(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	image := []byte("test image")
	dir := t.TempDir()
	imagePath := filepath.Join(dir, "sticky-idf-v0.3.0.bin")
	if err := os.WriteFile(imagePath, image, 0o644); err != nil {
		t.Fatal(err)
	}
	signed, err := otamanifest.Sign(otamanifest.Manifest{
		Schema: otamanifest.Schema, Hardware: "sticky", Family: "idf",
		Version: "0.3.0", SHA256: otamanifest.SHA256Hex(image),
	}, priv)
	if err != nil {
		t.Fatal(err)
	}
	manifestPath := imagePath + ".manifest"
	if err := os.WriteFile(manifestPath, otamanifest.Format(signed), 0o644); err != nil {
		t.Fatal(err)
	}

	// Without a public key the command must not claim that the signature was
	// verified.
	if err := runVerify([]string{"-manifest", manifestPath, "-image", imagePath}); err == nil ||
		!strings.Contains(err.Error(), "public-key") {
		t.Fatalf("verify without -public-key: %v", err)
	}
	pubHex := hex.EncodeToString(priv.Public().(ed25519.PublicKey))
	if err := runVerify([]string{"-manifest", manifestPath, "-image", imagePath, "-public-key", pubHex}); err != nil {
		t.Fatalf("verify with trusted key: %v", err)
	}
	otherPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := runVerify([]string{"-manifest", manifestPath, "-image", imagePath,
		"-public-key", hex.EncodeToString(otherPub)}); err == nil {
		t.Fatal("verify with another key must fail")
	}
}

func TestInferImageNameMatchesServerParser(t *testing.T) {
	for _, tc := range []struct {
		path, hardware, version string
		ok                      bool
	}{
		{"sticky-idf-v0.3.0.bin", "sticky", "0.3.0", true},
		{"sticky-idf-0.3.0.bin", "sticky", "0.3.0", true},
		{"e-paper-idf-v1.2.0-idf-rc.1.bin", "e-paper", "1.2.0-idf-rc.1", true},
		{"sticky-v0.3.0.bin", "", "", false},
		{"sticky-idf-v.bin", "", "", false},
		{"Sticky-idf-v0.3.0.bin", "", "", false},
		{"sticky-idf-v1..2.bin", "", "", false},
	} {
		hardware, version, err := inferImageName(tc.path)
		if tc.ok {
			if err != nil || hardware != tc.hardware || version != tc.version {
				t.Fatalf("%s: %q %q %v, want %q %q", tc.path, hardware, version, err, tc.hardware, tc.version)
			}
		} else if err == nil {
			t.Fatalf("%s must be rejected: %q %q", tc.path, hardware, version)
		}
	}
}
