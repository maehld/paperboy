// Command ota-sign manages the Ed25519 signing key and the signed OTA
// manifests of the own ESP-IDF firmware family (ADR 0234).
//
// The private key never belongs in the repository or in the Paperboy server.
// Release automation passes it through a GitHub Actions secret; the firmware
// carries only the pinned public keys.
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/maehld/paperboy/server/internal/ident"
	"github.com/maehld/paperboy/server/internal/otamanifest"
	"github.com/maehld/paperboy/server/internal/semver"
)

const usage = `usage:
  ota-sign keygen -out <private-key-file>
  ota-sign public-key -key <private-key-file> [-cpp]
  ota-sign sign -key <private-key-file> -image <image.bin> [-hardware H] [-version V] [-family idf] [-out manifest]
  ota-sign verify -manifest <file> -public-key <64-hex> [-public-key <64-hex>]... [-image <image.bin>] [-hardware H] [-family F] [-version V]
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "keygen":
		err = runKeygen(os.Args[2:])
	case "public-key":
		err = runPublicKey(os.Args[2:])
	case "sign":
		err = runSign(os.Args[2:])
	case "verify":
		err = runVerify(os.Args[2:])
	case "-h", "--help", "help":
		fmt.Print(usage)
		return
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "ota-sign: %v\n", err)
		os.Exit(1)
	}
}

// readSeed reads a 32-byte Ed25519 seed stored as 64 hex characters. The
// read buffer and seed copy are zeroed after use.
func readSeed(path string) (ed25519.PrivateKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	defer clear(data)
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) != 64 {
		return nil, fmt.Errorf("%s: expected a 64-character hex Ed25519 seed", path)
	}
	var seed [ed25519.SeedSize]byte
	defer clear(seed[:])
	if _, err := hex.Decode(seed[:], trimmed); err != nil {
		return nil, fmt.Errorf("%s: expected a 64-character hex Ed25519 seed", path)
	}
	return ed25519.NewKeyFromSeed(seed[:]), nil
}

func cppEntry(keyID string, pub ed25519.PublicKey) string {
	var b strings.Builder
	fmt.Fprintf(&b, "  {\"%s\", {", keyID)
	for i, v := range pub {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "0x%02x", v)
	}
	b.WriteString("}},\n")
	return b.String()
}

func runKeygen(args []string) error {
	fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	out := fs.String("out", "", "path of the private key file (created with mode 0600)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *out == "" {
		return fmt.Errorf("keygen needs -out <private-key-file>")
	}
	if dir := filepath.Dir(*out); dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	defer clear(priv)
	seed := priv.Seed()
	defer clear(seed)
	var text [65]byte
	hex.Encode(text[:64], seed)
	text[64] = '\n'
	defer clear(text[:])
	file, err := os.OpenFile(*out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := file.Write(text[:]); err != nil {
		file.Close()
		os.Remove(*out)
		return err
	}
	if err := file.Close(); err != nil {
		os.Remove(*out)
		return err
	}
	if err := os.Chmod(*out, 0o600); err != nil {
		os.Remove(*out)
		return err
	}
	keyID := otamanifest.KeyID(pub)
	fmt.Printf("key_id: %s\n", keyID)
	fmt.Printf("public_key: %s\n", hex.EncodeToString(pub))
	fmt.Printf("private_key: %s (mode 0600; keep it out of the repository)\n", *out)
	fmt.Print(cppEntry(keyID, pub))
	return nil
}

func runPublicKey(args []string) error {
	fs := flag.NewFlagSet("public-key", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	keyPath := fs.String("key", "", "private key file")
	cpp := fs.Bool("cpp", false, "print a pinned-key table entry for ota_keys.h")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *keyPath == "" {
		return fmt.Errorf("public-key needs -key <private-key-file>")
	}
	priv, err := readSeed(*keyPath)
	if err != nil {
		return err
	}
	defer clear(priv)
	pub := priv.Public().(ed25519.PublicKey)
	keyID := otamanifest.KeyID(pub)
	fmt.Printf("key_id: %s\n", keyID)
	fmt.Printf("public_key: %s\n", hex.EncodeToString(pub))
	if *cpp {
		fmt.Print(cppEntry(keyID, pub))
	}
	return nil
}

// inferImageName parses an own-family image name the same way as Paperboy's
// parseFirmwareFileName: <hardware>-idf-v<version>.bin, with the old spelling
// without v, scanning from the left so a prerelease that contains -idf- stays
// part of the version.
func inferImageName(path string) (hardware, version string, err error) {
	base, ok := strings.CutSuffix(filepath.Base(path), ".bin")
	if !ok {
		return "", "", fmt.Errorf("%s: expected an IDF image named <hardware>-idf-v<version>.bin", path)
	}
	for i := 1; i < len(base); i++ {
		if base[i] != '-' {
			continue
		}
		hw := base[:i]
		if !ident.Valid(hw) {
			continue
		}
		rest, found := strings.CutPrefix(base[i+1:], "idf-")
		if !found {
			continue
		}
		ver := strings.TrimPrefix(rest, "v")
		if _, ok := semver.Parse(ver); !ok {
			continue
		}
		return hw, ver, nil
	}
	return "", "", fmt.Errorf("%s: expected an IDF image named <hardware>-idf-v<version>.bin", path)
}

func runSign(args []string) error {
	fs := flag.NewFlagSet("sign", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	keyPath := fs.String("key", "", "private key file")
	imagePath := fs.String("image", "", "firmware image to sign")
	hardware := fs.String("hardware", "", "hardware name (default: from the image file name)")
	family := fs.String("family", "idf", "image family")
	version := fs.String("version", "", "firmware version without v (default: from the image file name)")
	outPath := fs.String("out", "", "manifest path (default: <image>.manifest)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *keyPath == "" || *imagePath == "" {
		return fmt.Errorf("sign needs -key and -image")
	}
	priv, err := readSeed(*keyPath)
	if err != nil {
		return err
	}
	defer clear(priv)
	inferredHW, inferredVersion, inferErr := inferImageName(*imagePath)
	if *hardware == "" {
		if inferErr != nil {
			return fmt.Errorf("sign needs -hardware: %w", inferErr)
		}
		*hardware = inferredHW
	}
	if *version == "" {
		if inferErr != nil {
			return fmt.Errorf("sign needs -version: %w", inferErr)
		}
		*version = inferredVersion
	}
	data, err := os.ReadFile(*imagePath)
	if err != nil {
		return err
	}
	m := otamanifest.Manifest{
		Schema:   otamanifest.Schema,
		Hardware: *hardware,
		Family:   *family,
		Version:  *version,
		SHA256:   otamanifest.SHA256Hex(data),
	}
	signed, err := otamanifest.Sign(m, priv)
	if err != nil {
		return err
	}
	target := *outPath
	if target == "" {
		target = *imagePath + ".manifest"
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".ota-manifest-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(otamanifest.Format(signed)); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		os.Remove(tmpName)
		return err
	}
	fmt.Printf("signed %s (hardware=%s family=%s version=%s key_id=%s sha256=%s)\n",
		target, signed.Hardware, signed.Family, signed.Version, signed.KeyID, signed.SHA256)
	return nil
}

func runVerify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	manifestPath := fs.String("manifest", "", "manifest file")
	imagePath := fs.String("image", "", "image file to compare with the manifest")
	hardware := fs.String("hardware", "", "expected hardware")
	family := fs.String("family", "", "expected family")
	version := fs.String("version", "", "expected version")
	var publicKeys []string
	fs.Func("public-key", "trusted public key as 64 hex characters (repeatable)", func(value string) error {
		publicKeys = append(publicKeys, value)
		return nil
	})
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *manifestPath == "" {
		return fmt.Errorf("verify needs -manifest")
	}
	if len(publicKeys) == 0 {
		return fmt.Errorf("verify needs at least one -public-key; a format and image check alone does not verify the signature")
	}
	raw, err := otamanifest.ReadFile(*manifestPath)
	if err != nil {
		return err
	}
	m, err := otamanifest.Parse(raw)
	if err != nil {
		return err
	}
	if *imagePath != "" {
		data, err := os.ReadFile(*imagePath)
		if err != nil {
			return err
		}
		if got := otamanifest.SHA256Hex(data); got != m.SHA256 {
			return fmt.Errorf("manifest sha256 %s does not match image %s", m.SHA256, got)
		}
	}
	if *hardware != "" && m.Hardware != *hardware {
		return fmt.Errorf("manifest hardware %q does not match %q", m.Hardware, *hardware)
	}
	if *family != "" && m.Family != *family {
		return fmt.Errorf("manifest family %q does not match %q", m.Family, *family)
	}
	if *version != "" && m.Version != *version {
		return fmt.Errorf("manifest version %q does not match %q", m.Version, *version)
	}
	trusted := map[string]ed25519.PublicKey{}
	for _, text := range publicKeys {
		rawKey, err := hex.DecodeString(strings.TrimSpace(text))
		if err != nil || len(rawKey) != ed25519.PublicKeySize {
			return fmt.Errorf("public key %q is not 64 hex characters", text)
		}
		pub := ed25519.PublicKey(rawKey)
		trusted[otamanifest.KeyID(pub)] = pub
	}
	if err := otamanifest.Verify(m, trusted); err != nil {
		return err
	}
	fmt.Printf("manifest ok (signature verified, hardware=%s family=%s version=%s key_id=%s sha256=%s)\n",
		m.Hardware, m.Family, m.Version, m.KeyID, m.SHA256)
	return nil
}
