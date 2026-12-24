package paperboy

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maehld/paperboy/server/internal/plan"
)

// concurrentSaveCodes runs fire n times after one start signal and counts the
// HTTP status codes.
func concurrentSaveCodes(t *testing.T, n int, fire func(i int) int) map[int]int {
	t.Helper()
	start := make(chan struct{})
	codes := make(chan int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			codes <- fire(i)
		}(i)
	}
	close(start)
	wg.Wait()
	close(codes)
	out := map[int]int{}
	for code := range codes {
		out[code]++
	}
	return out
}

// TestConcurrentPageSavesHaveOneWinner checks that two saves with the same base
// hash cannot both pass the conflict check. Exactly one succeeds and keeps the
// old version in history (issue #853).
func TestConcurrentPageSavesHaveOneWinner(t *testing.T) {
	s := editorServer(t)
	writePage(t, s, "solar", "", pageWithVariant)
	var read editorPage
	request(t, s, http.MethodGet, "/api/pages/solar", nil, &read)

	codes := concurrentSaveCodes(t, 8, func(i int) int {
		tmpl := *read.Template
		tmpl.Title = fmt.Sprintf("Save %d", i)
		return request(t, s, http.MethodPut, "/api/pages/solar",
			pageSave{Hash: read.Hash, Template: &tmpl}, nil).Code
	})
	if codes[http.StatusOK] != 1 || codes[http.StatusConflict] != 7 {
		t.Fatalf("page save statuses: %v", codes)
	}
	cfg := s.config()
	if n := historyCount(t, cfg, historyPages, "solar"); n != 1 {
		t.Fatalf("page history versions: %d, want 1", n)
	}
	if old := stringOfHistory(t, cfg, historyPages, "solar"); !strings.Contains(old, "title: Solar") {
		t.Fatalf("page history lost the original version:\n%s", old)
	}
}

// TestConcurrentPlanSavesHaveOneWinner checks the same rule for plan saves.
func TestConcurrentPlanSavesHaveOneWinner(t *testing.T) {
	s, _ := testServer(t)
	writePlan(t, s, "tour", "pages: [solar]\n")
	var read editorPlan
	request(t, s, http.MethodGet, "/api/plans/tour", nil, &read)

	codes := concurrentSaveCodes(t, 8, func(i int) int {
		changed := *read.Plan
		changed.OnRefresh = plan.RefreshFirst
		return request(t, s, http.MethodPut, "/api/plans/tour",
			planSave{Hash: read.Hash, Plan: &changed}, nil).Code
	})
	if codes[http.StatusOK] != 1 || codes[http.StatusConflict] != 7 {
		t.Fatalf("plan save statuses: %v", codes)
	}
	if n := historyCount(t, s.config(), historyPlans, "tour"); n != 1 {
		t.Fatalf("plan history versions: %d, want 1", n)
	}
}

// TestConcurrentManifestSavesHaveOneWinner checks the manifest save cycle.
func TestConcurrentManifestSavesHaveOneWinner(t *testing.T) {
	s := configEditorServer(t, baseManifest, nil)
	var state manifestState
	request(t, s, http.MethodGet, "/api/config", nil, &state)

	codes := concurrentSaveCodes(t, 8, func(i int) int {
		form := manifestSaveForm(state.Form)
		form.Language = "en"
		return request(t, s, http.MethodPut, "/api/config",
			manifestSave{Hash: state.Hash, Form: form}, nil).Code
	})
	if codes[http.StatusOK] != 1 || codes[http.StatusConflict] != 7 {
		t.Fatalf("manifest save statuses: %v", codes)
	}
	cfg := s.config()
	if !strings.Contains(mustReadFile(t, cfg.ManifestPath()), "language: en") {
		t.Fatal("the winning manifest save was not written")
	}
	if n := historyCount(t, cfg, historyConfig, manifestHistoryLabel); n != 1 {
		t.Fatalf("manifest history versions: %d, want 1", n)
	}
}

// TestConcurrentPluginSavesHaveOneWinner checks the plugin config save cycle.
func TestConcurrentPluginSavesHaveOneWinner(t *testing.T) {
	s := configEditorServer(t, baseManifest, map[string]string{
		"plugins/weather.yaml": "timeout: 20s\nconfig: {}\n",
	})
	var state pluginState
	request(t, s, http.MethodGet, "/api/config/plugins/weather", nil, &state)

	codes := concurrentSaveCodes(t, 8, func(i int) int {
		form := pluginSaveForm(state.Form)
		form.Timeout = "30s"
		return request(t, s, http.MethodPut, "/api/config/plugins/weather",
			pluginSave{Hash: state.Hash, Form: form}, nil).Code
	})
	if codes[http.StatusOK] != 1 || codes[http.StatusConflict] != 7 {
		t.Fatalf("plugin save statuses: %v", codes)
	}
	cfg := s.config()
	if !strings.Contains(mustReadFile(t, cfg.PluginConfigPath("weather")), "timeout: 30s") {
		t.Fatal("the winning plugin save was not written")
	}
	if n := historyCount(t, cfg, historyPlugins, "weather"); n != 1 {
		t.Fatalf("plugin history versions: %d, want 1", n)
	}
}

// TestSaveWaitsForTheFileLock checks that an editor save holds the per-file
// lock over its read-check-write cycle and drops the lock entry afterwards.
func TestSaveWaitsForTheFileLock(t *testing.T) {
	s := editorServer(t)
	writePage(t, s, "solar", "", pageWithVariant)
	var read editorPage
	request(t, s, http.MethodGet, "/api/pages/solar", nil, &read)
	path := filepath.Join(s.config().Pages, "solar.yaml")
	unlock := s.lockFile(path)
	done := make(chan int, 1)
	go func() {
		tmpl := *read.Template
		tmpl.Title = "Locked"
		done <- request(t, s, http.MethodPut, "/api/pages/solar",
			pageSave{Hash: read.Hash, Template: &tmpl}, nil).Code
	}()
	select {
	case code := <-done:
		unlock()
		t.Fatalf("save finished while the file lock was held: %d", code)
	case <-time.After(50 * time.Millisecond):
	}
	unlock()
	select {
	case code := <-done:
		if code != http.StatusOK {
			t.Fatalf("save after unlock: %d", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("save did not continue after the file lock was released")
	}
	s.fileLocksMu.Lock()
	left := len(s.fileLocks)
	s.fileLocksMu.Unlock()
	if left != 0 {
		t.Fatalf("file lock entries left: %d", left)
	}
}
