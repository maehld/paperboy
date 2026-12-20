package paperboy

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maehld/paperboy/server/internal/download"
	"github.com/maehld/paperboy/server/internal/otamanifest"
)

// testOTAKey returns a throwaway signing key for tests. The operator key is
// never used by tests (ADR 0234).
func testOTAKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return priv
}

// writeSignedFirmwareManifest signs an existing image and writes the manifest
// next to it as <image>.manifest.
func writeSignedFirmwareManifest(t *testing.T, imagePath string, priv ed25519.PrivateKey, manifest otamanifest.Manifest) otamanifest.Manifest {
	t.Helper()
	signed, err := otamanifest.Sign(manifest, priv)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imagePath+".manifest", otamanifest.Format(signed), 0o644); err != nil {
		t.Fatal(err)
	}
	return signed
}

// writeSignedIDFImage writes an own-family image and its signed manifest.
func writeSignedIDFImage(t *testing.T, dir, hardware, version, content string, priv ed25519.PrivateKey) string {
	t.Helper()
	name := hardware + "-idf-v" + version + ".bin"
	path := filepath.Join(dir, name)
	writePageFile(t, path, content)
	writeSignedFirmwareManifest(t, path, priv, otamanifest.Manifest{
		Schema:   otamanifest.Schema,
		Hardware: hardware,
		Family:   firmwareFamilyIDF,
		Version:  version,
		SHA256:   otamanifest.SHA256Hex([]byte(content)),
	})
	return path
}

func TestSignedIDFOfferIncludesManifest(t *testing.T) {
	s, dev := firmwareServer(t)
	priv := testOTAKey(t)
	dir := s.config().FirmwareDir
	writeSignedIDFImage(t, dir, "sticky", "0.10.0", "own image", priv)

	// ESPHome keeps its old offer without a manifest (ADR 0232, 0234).
	esphome := offerOf(displayPage(t, s, dev))
	if esphome == nil || esphome["family"] != firmwareFamilyESPHome ||
		esphome["path"] != "/firmware/sticky-v0.10.0.bin" || esphome["md5"] != md5Hex("new image") {
		t.Fatalf("esphome offer: %v", esphome)
	}
	if _, has := esphome["manifest"]; has {
		t.Fatalf("esphome offer must carry no manifest: %v", esphome)
	}

	dev.req.Family = firmwareFamilyIDF
	offer := offerOf(displayPage(t, s, dev))
	if offer == nil || offer["version"] != "0.10.0" || offer["path"] != "/firmware/sticky-idf-v0.10.0.bin" ||
		offer["family"] != firmwareFamilyIDF || offer["md5"] != md5Hex("own image") {
		t.Fatalf("idf offer: %v", offer)
	}
	manifest, ok := offer["manifest"].(map[string]any)
	if !ok {
		t.Fatalf("idf offer lacks manifest: %v", offer)
	}
	if manifest["schema"] != float64(1) || manifest["hardware"] != "sticky" || manifest["family"] != firmwareFamilyIDF ||
		manifest["version"] != "0.10.0" || manifest["sha256"] != otamanifest.SHA256Hex([]byte("own image")) ||
		manifest["key_id"] != otamanifest.KeyID(priv.Public().(ed25519.PublicKey)) ||
		len(manifest["signature"].(string)) != 128 {
		t.Fatalf("manifest fields: %v", manifest)
	}
	if rec := fetchImage(t, s, offer["path"].(string)); rec.Code != 200 || rec.Body.String() != "own image" {
		t.Fatalf("idf download: %d %q", rec.Code, rec.Body)
	}
	body := htmlRequest(t, s, "/ui/system/firmware").Body.String()
	if !strings.Contains(body, "valid (key "+manifest["key_id"].(string)+")") {
		t.Fatalf("firmware page lacks manifest status: %s", body)
	}
	if _, issues, ok := strings.Cut(body, "Ignored firmware files"); ok && strings.Contains(issues, "sticky-idf-v0.10.0.bin.manifest") {
		t.Fatalf("a valid manifest must not be listed as ignored: %s", issues)
	}
}

func TestIDFImageWithheldWithoutValidManifest(t *testing.T) {
	cases := []struct {
		name     string
		manifest func(t *testing.T, imagePath string, priv ed25519.PrivateKey)
		want     string
	}{
		{"missing", func(t *testing.T, imagePath string, priv ed25519.PrivateKey) {}, "manifest missing"},
		{"malformed", func(t *testing.T, imagePath string, priv ed25519.PrivateKey) {
			if err := os.WriteFile(imagePath+".manifest", []byte("not a manifest\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "manifest invalid"},
		{"wrong hash", func(t *testing.T, imagePath string, priv ed25519.PrivateKey) {
			writeSignedFirmwareManifest(t, imagePath, priv, otamanifest.Manifest{
				Schema: otamanifest.Schema, Hardware: "sticky", Family: firmwareFamilyIDF,
				Version: "0.10.0", SHA256: otamanifest.SHA256Hex([]byte("other image")),
			})
		}, "does not match image"},
		{"wrong hardware", func(t *testing.T, imagePath string, priv ed25519.PrivateKey) {
			writeSignedFirmwareManifest(t, imagePath, priv, otamanifest.Manifest{
				Schema: otamanifest.Schema, Hardware: "e1001", Family: firmwareFamilyIDF,
				Version: "0.10.0", SHA256: otamanifest.SHA256Hex([]byte("own image")),
			})
		}, "hardware"},
		{"wrong version", func(t *testing.T, imagePath string, priv ed25519.PrivateKey) {
			writeSignedFirmwareManifest(t, imagePath, priv, otamanifest.Manifest{
				Schema: otamanifest.Schema, Hardware: "sticky", Family: firmwareFamilyIDF,
				Version: "0.9.0", SHA256: otamanifest.SHA256Hex([]byte("own image")),
			})
		}, "version"},
		{"wrong family", func(t *testing.T, imagePath string, priv ed25519.PrivateKey) {
			writeSignedFirmwareManifest(t, imagePath, priv, otamanifest.Manifest{
				Schema: otamanifest.Schema, Hardware: "sticky", Family: firmwareFamilyESPHome,
				Version: "0.10.0", SHA256: otamanifest.SHA256Hex([]byte("own image")),
			})
		}, "family"},
		{"wrong schema", func(t *testing.T, imagePath string, priv ed25519.PrivateKey) {
			signed := writeSignedFirmwareManifest(t, imagePath, priv, otamanifest.Manifest{
				Schema: otamanifest.Schema, Hardware: "sticky", Family: firmwareFamilyIDF,
				Version: "0.10.0", SHA256: otamanifest.SHA256Hex([]byte("own image")),
			})
			text := strings.Replace(string(otamanifest.Format(signed)), "schema: 1", "schema: 2", 1)
			if err := os.WriteFile(imagePath+".manifest", []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "manifest invalid"},
		{"oversized", func(t *testing.T, imagePath string, priv ed25519.PrivateKey) {
			if err := os.WriteFile(imagePath+".manifest", []byte(strings.Repeat("x", otamanifest.MaxSize+1)), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "larger"},
		{"bad signature format", func(t *testing.T, imagePath string, priv ed25519.PrivateKey) {
			signed := writeSignedFirmwareManifest(t, imagePath, priv, otamanifest.Manifest{
				Schema: otamanifest.Schema, Hardware: "sticky", Family: firmwareFamilyIDF,
				Version: "0.10.0", SHA256: otamanifest.SHA256Hex([]byte("own image")),
			})
			text := string(otamanifest.Format(signed))
			text = strings.Replace(text, "signature: ", "signature: zz", 1)
			if err := os.WriteFile(imagePath+".manifest", []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "manifest invalid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureLog(t)
			s, dev := firmwareServer(t)
			dir := s.config().FirmwareDir
			priv := testOTAKey(t)
			imagePath := filepath.Join(dir, "sticky-idf-v0.10.0.bin")
			writePageFile(t, imagePath, "own image")
			tc.manifest(t, imagePath, priv)
			dev.req.Family = firmwareFamilyIDF
			for i := 0; i < 2; i++ {
				if offer := offerOf(displayPage(t, s, dev)); offer != nil {
					t.Fatalf("invalid manifest must withhold the offer: %v", offer)
				}
			}
			if n := strings.Count(logs(), "firmware image withheld"); n != 1 {
				t.Fatalf("withheld image must log once, got %d:\n%s", n, logs())
			}
			if !strings.Contains(logs(), tc.want) {
				t.Fatalf("log lacks %q:\n%s", tc.want, logs())
			}
			body := htmlRequest(t, s, "/ui/system/firmware").Body.String()
			if !strings.Contains(body, "sticky-idf-v0.10.0.bin") || !strings.Contains(body, "manifest") {
				t.Fatalf("firmware page lacks diagnostics: %s", body)
			}
			if _, issues, ok := strings.Cut(body, "Ignored firmware files"); ok && strings.Contains(issues, "sticky-idf-v0.10.0.bin.manifest") {
				t.Fatalf("manifest must not be listed as ignored: %s", issues)
			}
		})
	}
}

func TestIDFImageWithheldFallsBackToValidOlder(t *testing.T) {
	logs := captureLog(t)
	s, dev := firmwareServer(t)
	dir := s.config().FirmwareDir
	priv := testOTAKey(t)
	writeSignedIDFImage(t, dir, "sticky", "0.9.0", "old valid image", priv)
	writePageFile(t, filepath.Join(dir, "sticky-idf-v0.10.0.bin"), "new unsigned image")
	dev.req.Family = firmwareFamilyIDF
	offer := offerOf(displayPage(t, s, dev))
	if offer == nil || offer["version"] != "0.9.0" || offer["path"] != "/firmware/sticky-idf-v0.9.0.bin" {
		t.Fatalf("valid older image must stay offered: %v", offer)
	}
	if !strings.Contains(logs(), "firmware image withheld") {
		t.Fatalf("the withheld newer image must be logged: %s", logs())
	}
}

func TestFirmwareBundleInstallsManifest(t *testing.T) {
	priv := testOTAKey(t)
	image := []byte("own image")
	signed, err := otamanifest.Sign(otamanifest.Manifest{
		Schema: otamanifest.Schema, Hardware: "sticky", Family: firmwareFamilyIDF,
		Version: "0.9.0", SHA256: otamanifest.SHA256Hex(image),
	}, priv)
	if err != nil {
		t.Fatal(err)
	}
	manifest := otamanifest.Format(signed)
	feed, srv := newReleaseFeed(t, "firmware-2026.12.20")
	feed.add("firmware-2026.12.20", download.FirmwareAsset, zipOf(t, map[string]string{
		"firmware/sticky-idf-v0.9.0.bin":          string(image),
		"firmware/sticky-idf-v0.9.0.bin.manifest": string(manifest),
	}))
	s := testDownloadServer(t, downloadConfig(t, srv.URL+"/repos/me/paperboy/releases", "", ""))
	if err := s.downloadFirmware(context.Background(), s.config()); err != nil {
		t.Fatal(err)
	}
	cfg := s.config()
	imagePath := filepath.Join(cfg.FirmwareDir, "sticky-idf-v0.9.0.bin")
	if got, err := os.ReadFile(imagePath); err != nil || string(got) != string(image) {
		t.Fatalf("image missing: %v %q", err, got)
	}
	if got, err := os.ReadFile(imagePath + ".manifest"); err != nil || string(got) != string(manifest) {
		t.Fatalf("manifest missing: %v %q", err, got)
	}
	dev := planDevice(t, s)
	dev.req.Hardware = "sticky"
	dev.req.Family = firmwareFamilyIDF
	dev.req.Battery = &syncBattery{Volts: 3.9}
	offer := offerOf(displayPage(t, s, dev))
	if offer == nil || offer["version"] != "0.9.0" || offer["family"] != firmwareFamilyIDF {
		t.Fatalf("offer after bundle install: %v", offer)
	}
	if _, ok := offer["manifest"].(map[string]any); !ok {
		t.Fatalf("offer lacks manifest: %v", offer)
	}
}

func TestPruneKeepsFirmwareManifests(t *testing.T) {
	s := pruneServer(t)
	cfg := s.config()
	priv := testOTAKey(t)
	writeSignedIDFImage(t, cfg.FirmwareDir, "sticky", "1.2.0", "own image 1.2.0", priv)
	writeSignedIDFImage(t, cfg.FirmwareDir, "sticky", "1.1.0", "own image 1.1.0", priv)
	writeSignedIDFImage(t, cfg.FirmwareDir, "sticky", "1.0.0", "own image 1.0.0", priv)
	if names := s.firmware.invalidNames(); len(names) != 0 {
		t.Fatalf("valid manifests must not be ignored files: %v", names)
	}
	remove, _ := s.prunePlan(cfg)
	removed := map[string]bool{}
	for _, f := range remove {
		removed[f.File] = true
	}
	for _, kept := range []string{
		"sticky-idf-v1.2.0.bin", "sticky-idf-v1.2.0.bin.manifest",
		"sticky-idf-v1.1.0.bin", "sticky-idf-v1.1.0.bin.manifest",
	} {
		if removed[kept] {
			t.Fatalf("newest image and its manifest must stay: %s", kept)
		}
	}
	if !removed["sticky-idf-v1.0.0.bin"] || !removed["sticky-idf-v1.0.0.bin.manifest"] {
		t.Fatalf("old image and its manifest must be pruneable: %v", removed)
	}
}
