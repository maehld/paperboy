package paperboy

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestHistoryKeepsVersionsAndMetadata(t *testing.T) {
	s, _ := testServer(t)
	cfg := s.config()
	for i := 0; i < historyRetention+3; i++ {
		if err := s.recordHistory(cfg, historyPages, "solar", []byte(fmt.Sprintf("version: %d\n", i)), historySourceUI); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(cfg.HistoryDir, historyPages, "solar")
	content, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	meta, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(content) != historyRetention || len(meta) != historyRetention {
		t.Fatalf("versions: %d content, %d metadata, want %d", len(content), len(meta), historyRetention)
	}
	// The oldest versions go first; the newest stays.
	newest := meta[len(meta)-1]
	data, err := os.ReadFile(newest)
	if err != nil {
		t.Fatal(err)
	}
	var m historyMeta
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if m.Source != historySourceUI || m.Path != "config/pages/solar.yaml" || m.Hash == "" || m.Time.IsZero() {
		t.Fatalf("metadata: %+v", m)
	}
	base := filepath.Base(newest)
	if got, err := os.ReadFile(filepath.Join(dir, base[:len(base)-len(".json")]+".yaml")); err != nil ||
		string(got) != fmt.Sprintf("version: %d\n", historyRetention+2) {
		t.Fatalf("newest content: %q %v", got, err)
	}
}

func TestHistorySkipsIdenticalContent(t *testing.T) {
	s, _ := testServer(t)
	cfg := s.config()
	for range 3 {
		if err := s.recordHistory(cfg, historyPlans, "tour", []byte("pages: [eins]\n"), historySourceUI); err != nil {
			t.Fatal(err)
		}
	}
	content, err := filepath.Glob(filepath.Join(cfg.HistoryDir, historyPlans, "tour", "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(content) != 1 {
		t.Fatalf("identical content must not add a version: %d", len(content))
	}
}

func TestNewClearsDownloadStaging(t *testing.T) {
	dir := t.TempDir()
	if _, err := New(&Config{Dir: dir, Profiles: map[string]Profile{"small": {Width: 40, Height: 20, PPI: 125}}}); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(dir, cacheDirName, tmpDirName, "half.zip")
	if err := os.WriteFile(stale, []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := New(&Config{Dir: dir, Profiles: map[string]Profile{"small": {Width: 40, Height: 20, PPI: 125}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("staging survived the start: %v", err)
	}
	if fi, err := os.Stat(filepath.Join(dir, cacheDirName, tmpDirName)); err != nil || !fi.IsDir() {
		t.Fatalf("staging directory: %v", err)
	}
}
