// Package otamanifest defines the signed OTA manifest of the own ESP-IDF
// firmware family (ADR 0234). The manifest is a fixed newline text format so
// the Go signer, the Paperboy server and the C++ firmware share one
// unambiguous signed byte sequence without JSON canonicalization.
package otamanifest

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/maehld/paperboy/server/internal/ident"
	"github.com/maehld/paperboy/server/internal/semver"
)

// Schema is the manifest schema version signed by the key.
const Schema = 1

// Header is the first line of every manifest and of its signed bytes.
const Header = "paperboy-ota-v1"

// MaxSize bounds a manifest file; a valid manifest is a few hundred bytes.
const MaxSize = 1024

// Manifest is one signed OTA image manifest.
type Manifest struct {
	Schema    int    `json:"schema"`
	Hardware  string `json:"hardware"`
	Family    string `json:"family"`
	Version   string `json:"version"`
	SHA256    string `json:"sha256"`    // lowercase hex of the image bytes
	KeyID     string `json:"key_id"`    // lowercase hex, first 8 bytes of SHA-256(public key)
	Signature string `json:"signature"` // lowercase hex, 64-byte Ed25519 signature
}

// KeyID returns the identifier of an Ed25519 public key: the first 8 bytes of
// SHA-256(public key) as 16 lowercase hex characters.
func KeyID(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:8])
}

// SHA256Hex returns the lowercase hex SHA-256 digest of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ReadFile reads a manifest file with a hard size bound of MaxSize bytes.
func ReadFile(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxSize {
		return nil, fmt.Errorf("manifest is larger than %d bytes", MaxSize)
	}
	return data, nil
}

// FileSHA256 returns the lowercase hex SHA-256 digest of a file.
func FileSHA256(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return SHA256Hex(data), nil
}

func lowerHex(s string, length int) bool {
	if len(s) != length {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// ValidateShape checks the fields and formats of a manifest without a key.
func ValidateShape(m Manifest) error {
	if m.Schema != Schema {
		return fmt.Errorf("schema %d: expected %d", m.Schema, Schema)
	}
	if !ident.Valid(m.Hardware) {
		return fmt.Errorf("hardware %q is not a valid name", m.Hardware)
	}
	if !ident.Valid(m.Family) {
		return fmt.Errorf("family %q is not a valid name", m.Family)
	}
	if _, ok := semver.Parse(m.Version); !ok {
		return fmt.Errorf("version %q is not a valid version", m.Version)
	}
	if !lowerHex(m.SHA256, 64) {
		return errors.New("sha256 must be 64 lowercase hex characters")
	}
	if !lowerHex(m.KeyID, 16) {
		return errors.New("key_id must be 16 lowercase hex characters")
	}
	if !lowerHex(m.Signature, 128) {
		return errors.New("signature must be 128 lowercase hex characters")
	}
	return nil
}

// Canonical returns the exact bytes an Ed25519 signature covers: the header,
// schema, hardware, family, version, sha256 and key_id lines, each terminated
// by one LF. The signature line is not part of the signed bytes.
func Canonical(m Manifest) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", Header)
	fmt.Fprintf(&b, "schema: %d\n", m.Schema)
	fmt.Fprintf(&b, "hardware: %s\n", m.Hardware)
	fmt.Fprintf(&b, "family: %s\n", m.Family)
	fmt.Fprintf(&b, "version: %s\n", m.Version)
	fmt.Fprintf(&b, "sha256: %s\n", m.SHA256)
	fmt.Fprintf(&b, "key_id: %s\n", m.KeyID)
	return []byte(b.String())
}

// Format returns the complete manifest text, including the signature line and
// its trailing LF.
func Format(m Manifest) []byte {
	var b strings.Builder
	b.Write(Canonical(m))
	fmt.Fprintf(&b, "signature: %s\n", m.Signature)
	return []byte(b.String())
}

// Parse reads a manifest strictly: exact header, exact field order, LF line
// endings, one trailing LF and no extra lines or whitespace.
func Parse(data []byte) (Manifest, error) {
	if len(data) > MaxSize {
		return Manifest{}, fmt.Errorf("manifest is larger than %d bytes", MaxSize)
	}
	if !strings.HasSuffix(string(data), "\n") {
		return Manifest{}, errors.New("manifest must end with a newline")
	}
	if strings.ContainsRune(string(data), '\r') {
		return Manifest{}, errors.New("manifest must use LF line endings")
	}
	lines := strings.Split(string(data), "\n")
	// Eight lines plus the empty string after the trailing LF.
	if len(lines) != 9 || lines[8] != "" {
		return Manifest{}, fmt.Errorf("manifest must have exactly 8 lines, got %d", len(lines)-1)
	}
	if lines[0] != Header {
		return Manifest{}, fmt.Errorf("manifest header %q: expected %q", lines[0], Header)
	}
	fields := []string{"schema", "hardware", "family", "version", "sha256", "key_id", "signature"}
	var m Manifest
	for i, name := range fields {
		prefix := name + ": "
		if !strings.HasPrefix(lines[i+1], prefix) {
			return Manifest{}, fmt.Errorf("line %d: expected %q", i+2, name)
		}
		value := strings.TrimPrefix(lines[i+1], prefix)
		if value == "" {
			return Manifest{}, fmt.Errorf("line %d: empty %s", i+2, name)
		}
		switch name {
		case "schema":
			if value != fmt.Sprintf("%d", Schema) {
				return Manifest{}, fmt.Errorf("schema %q: expected %d", value, Schema)
			}
			m.Schema = Schema
		case "hardware":
			m.Hardware = value
		case "family":
			m.Family = value
		case "version":
			m.Version = value
		case "sha256":
			m.SHA256 = value
		case "key_id":
			m.KeyID = value
		case "signature":
			m.Signature = value
		}
	}
	if err := ValidateShape(m); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// Sign fills key_id and signature over the canonical bytes. The other fields
// must already be valid; schema defaults to Schema when zero.
func Sign(m Manifest, priv ed25519.PrivateKey) (Manifest, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return Manifest{}, errors.New("invalid Ed25519 private key")
	}
	if m.Schema == 0 {
		m.Schema = Schema
	}
	pub := priv.Public().(ed25519.PublicKey)
	m.KeyID = KeyID(pub)
	m.Signature = strings.Repeat("0", 128)
	if err := ValidateShape(m); err != nil {
		return Manifest{}, err
	}
	sig := ed25519.Sign(priv, Canonical(m))
	m.Signature = hex.EncodeToString(sig)
	return m, nil
}

// VerifySignature checks the signature against one public key.
func VerifySignature(m Manifest, pub ed25519.PublicKey) error {
	if err := ValidateShape(m); err != nil {
		return err
	}
	if len(pub) != ed25519.PublicKeySize {
		return errors.New("invalid Ed25519 public key")
	}
	if got := KeyID(pub); got != m.KeyID {
		return fmt.Errorf("key id %s does not match public key %s", m.KeyID, got)
	}
	sig, err := hex.DecodeString(m.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("signature is not valid hex")
	}
	if !ed25519.Verify(pub, Canonical(m), sig) {
		return errors.New("signature verification failed")
	}
	return nil
}

// Verify checks the manifest against a set of trusted public keys keyed by key
// id. A key id missing from trusted is unknown or revoked.
func Verify(m Manifest, trusted map[string]ed25519.PublicKey) error {
	if err := ValidateShape(m); err != nil {
		return err
	}
	pub, ok := trusted[m.KeyID]
	if !ok {
		return fmt.Errorf("unknown or revoked key id %s", m.KeyID)
	}
	return VerifySignature(m, pub)
}

// ValidateForImage checks that the manifest names the expected hardware,
// family and version and that its SHA-256 matches the image bytes.
func ValidateForImage(m Manifest, hardware, family, version string, image []byte) error {
	if err := ValidateShape(m); err != nil {
		return err
	}
	if m.Hardware != hardware {
		return fmt.Errorf("manifest hardware %q does not match %q", m.Hardware, hardware)
	}
	if m.Family != family {
		return fmt.Errorf("manifest family %q does not match %q", m.Family, family)
	}
	if m.Version != version {
		return fmt.Errorf("manifest version %q does not match %q", m.Version, version)
	}
	if got := SHA256Hex(image); got != m.SHA256 {
		return fmt.Errorf("manifest sha256 %s does not match image %s", m.SHA256, got)
	}
	return nil
}
