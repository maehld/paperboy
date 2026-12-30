package paperboy

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestQueueAndAlertWaitForDeviceStateLock checks that queueing, clearing and
// manual alerts take the per-device state lock before they change and save the
// state, like a sync does (ADR 0211).
func TestQueueAndAlertWaitForDeviceStateLock(t *testing.T) {
	s, _ := planServer(t, testPlan)
	planDevice(t, s)
	cfg := s.config()
	cfg.Devices[0].AlertMethods = &[]string{alertBeep}
	d := &cfg.Devices[0]
	key := d.stateKey()

	runBlocked := func(t *testing.T, what string, start func(), unchanged func() bool) {
		t.Helper()
		unlock := s.lockState(key)
		started := make(chan struct{})
		done := make(chan struct{})
		go func() {
			close(started)
			start()
			close(done)
		}()
		<-started
		select {
		case <-done:
			unlock()
			t.Fatalf("%s ran while another request held the device lock", what)
		case <-time.After(50 * time.Millisecond):
		}
		s.mu.Lock()
		ok := unchanged()
		s.mu.Unlock()
		if !ok {
			unlock()
			t.Fatalf("%s changed the state without the device lock", what)
		}
		unlock()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatalf("%s did not continue after the device lock was released", what)
		}
	}

	runBlocked(t, "queue", func() {
		if code := s.queuePage(context.Background(), cfg, d, "zwei"); code != "" {
			t.Errorf("queue refused: %s", code)
		}
	}, func() bool {
		st := s.state[key]
		return st == nil || st.PendingPage == nil
	})

	runBlocked(t, "clear", func() { s.clearQueuedPage(d) }, func() bool {
		st := s.state[key]
		return st != nil && st.PendingPage != nil
	})

	runBlocked(t, "alert", func() {
		if code := s.queueAlert(d); code != "" {
			t.Errorf("alert refused: %s", code)
		}
	}, func() bool {
		st := s.state[key]
		return st == nil || st.PendingAlert == nil
	})
}

// TestConcurrentSyncQueueAndAlertKeepStateFileCurrent checks that concurrent
// syncs and queue or alert writers cannot let an older snapshot overwrite a
// newer state on disk.
func TestConcurrentSyncQueueAndAlertKeepStateFileCurrent(t *testing.T) {
	s, _ := planServer(t, "pages: [eins, zwei]\nrefresh: 5m\n")
	dev := planDevice(t, s)
	cfg := s.config()
	cfg.Devices[0].AlertMethods = &[]string{alertBeep}
	d := &cfg.Devices[0]
	key := d.stateKey()
	body := `{"firmware":"0.4.0","hardware":"sticky","family":"idf","reason":"timer"}`

	var wg sync.WaitGroup
	for range 12 {
		wg.Add(3)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/api/device/sync", strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+dev.key)
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Errorf("sync: %d %s", rec.Code, rec.Body)
			}
		}()
		go func() {
			defer wg.Done()
			if code := s.queuePage(context.Background(), cfg, d, "zwei"); code != "" {
				t.Errorf("queue refused: %s", code)
			}
		}()
		go func() {
			defer wg.Done()
			if code := s.queueAlert(d); code != "" {
				t.Errorf("alert refused: %s", code)
			}
		}()
	}
	wg.Wait()

	s.mu.Lock()
	want := s.stateSnapshotLocked(s.state[key])
	s.mu.Unlock()
	got, err := os.ReadFile(deviceStateFile(s.devicesDir, key))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("state file is an older snapshot:\nfile:   %s\nmemory: %s", got, want)
	}
}
