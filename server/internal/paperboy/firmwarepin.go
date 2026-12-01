package paperboy

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

// The instance-wide firmware.version of ADR 0060 moved to the device files
// (ADR 0188). A v4.1 manifest still parses, but the key has no effect. The
// manifest editor offers the one-time move: it writes the pin into every device
// file without one and removes the key, under the write rules of the editors.

// pinDeviceFile is one device file the action rewrites.
type pinDeviceFile struct {
	id   string
	path string
	old  []byte
	next []byte
}

// handlePinDevices moves the deprecated firmware.version to the device files.
func (s *Server) handlePinDevices(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	cfg := s.config()
	pin := strings.TrimSpace(cfg.DeprecatedFirmwareVersion)
	if _, ok := pinVersion(pin); !ok {
		http.Redirect(w, r, "/ui/config?error="+url.QueryEscape("the manifest sets no valid firmware.version"), http.StatusSeeOther)
		return
	}
	manifestPath := cfg.ManifestPath()
	manifestData, err := os.ReadFile(manifestPath)
	if err != nil {
		s.renderManifestError(w, cfg, writeStatus(err), err.Error(), nil)
		return
	}
	if hash := r.PostFormValue("hash"); hash != "" && fileHash(manifestData) != hash {
		s.renderManifestError(w, cfg, http.StatusConflict,
			"the manifest changed on disk; read it again before moving the pin", nil)
		return
	}
	files, err := pinDeviceFiles(cfg, pin)
	if err != nil {
		s.renderManifestError(w, cfg, writeStatus(err), err.Error(), nil)
		return
	}
	// A read-only tree answers before the first write, like the editors.
	for _, f := range files {
		if !writableFor(f.path) {
			s.renderManifestError(w, cfg, http.StatusForbidden,
				"the target directory is read-only on this instance: no device file can be pinned", nil)
			return
		}
	}
	if !writableFor(manifestPath) {
		s.renderManifestError(w, cfg, http.StatusForbidden,
			"config/ is read-only on this instance: the pin cannot be moved", nil)
		return
	}
	nextManifest, err := withoutFirmwareVersion(manifestData)
	if err != nil {
		s.renderManifestError(w, cfg, http.StatusInternalServerError, err.Error(), nil)
		return
	}
	// The device files come first. A failure keeps the manifest as it is, and a
	// second run pins the rest: every write is idempotent.
	for _, f := range files {
		cur := editedFile{path: f.path, data: f.old, exists: true}
		if err := s.keepAndWrite(cfg, cur, historyDevices, f.id, f.next, "device"); err != nil {
			s.renderManifestError(w, cfg, writeStatus(err),
				fmt.Sprintf("pinned %d of %d devices: %v", pinnedCount(files, f.id), len(files), err), nil)
			return
		}
	}
	cur := editedFile{path: manifestPath, data: manifestData, exists: true}
	if err := s.keepAndWrite(cfg, cur, historyConfig, manifestHistoryLabel, nextManifest, "manifest"); err != nil {
		s.renderManifestError(w, cfg, writeStatus(err), err.Error(), nil)
		return
	}
	slog.Info("firmware pin moved to the device files", "version", pin, "devices", len(files))
	http.Redirect(w, r, fmt.Sprintf("/ui/config?pinned=%d", len(files)), http.StatusSeeOther)
}

// pinDeviceFiles collects the device files that carry no pin and builds their
// new content. It validates every file first, so the action never writes a
// device the loader would reject.
func pinDeviceFiles(cfg *Config, pin string) ([]pinDeviceFile, error) {
	names, err := deviceFileNames(cfg.DevicesDir)
	if err != nil {
		return nil, err
	}
	pinned := "v" + strings.TrimPrefix(strings.TrimSpace(pin), "v")
	var files []pinDeviceFile
	for _, name := range names {
		path := filepath.Join(cfg.DevicesDir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		f, err := parseDeviceFile(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if f.Firmware != "" {
			continue // hold or an own pin
		}
		id := deviceID(name)
		f.Firmware = pinned
		if err := f.validate(id); err != nil {
			return nil, err
		}
		dev := f.device(id)
		if err := cfg.validateDevice(&dev); err != nil {
			return nil, err
		}
		next, err := encodeDeviceFile(&f)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		files = append(files, pinDeviceFile{id: id, path: path, old: data, next: next})
	}
	return files, nil
}

// pinnedCount counts the files before the one that failed.
func pinnedCount(files []pinDeviceFile, failed string) int {
	n := 0
	for _, f := range files {
		if f.id == failed {
			break
		}
		n++
	}
	return n
}

// withoutFirmwareVersion removes firmware.version from the manifest and keeps
// the comments. An empty firmware section goes with it.
func withoutFirmwareVersion(data []byte) ([]byte, error) {
	doc, root, err := yamlDocumentRoot(data)
	if err != nil {
		return nil, err
	}
	if !removeMappingKey(root, "firmware", "version") {
		return data, nil
	}
	if fw := mappingValue(root, "firmware"); fw != nil {
		if fw.Kind == 0 || isNullNode(fw) || fw.Kind == yaml.MappingNode && len(fw.Content) == 0 {
			removeMappingKey(root, "firmware")
		}
	}
	return marshalDocument(doc)
}

// devicesWithoutPin counts the device files the action would rewrite.
func devicesWithoutPin(cfg *Config) int {
	names, err := deviceFileNames(cfg.DevicesDir)
	if err != nil {
		return 0
	}
	n := 0
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(cfg.DevicesDir, name))
		if err != nil {
			continue
		}
		f, err := parseDeviceFile(data)
		if err != nil {
			continue
		}
		if f.Firmware == "" {
			n++
		}
	}
	return n
}
