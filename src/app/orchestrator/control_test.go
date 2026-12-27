package orchestrator

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestBackupBusyAndRetry(t *testing.T) {
	o := &Orchestrator{}
	o.opts.ConfigPath = filepath.Join(t.TempDir(), "missing")
	mux := newControlMux(controlHandlers{onBackup: o.runBackup})
	backup := func() int {
		resp := httptest.NewRecorder()
		mux.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/backup", nil))
		return resp.Code
	}

	o.backupRunning.Store(true)
	if got := backup(); got != http.StatusConflict || !o.backupRunning.Load() {
		t.Fatalf("busy backup returned %d, active=%t", got, o.backupRunning.Load())
	}
	o.backupRunning.Store(false)
	if got := backup(); got != http.StatusInternalServerError || o.backupRunning.Load() {
		t.Fatalf("failed backup returned %d, active=%t", got, o.backupRunning.Load())
	}
	if err := o.runBackup(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("retry should reach the missing config, got %v", err)
	}
	if events := o.events.snapshot(0); len(events) != 2 || events[0].Type != eventBackupFailed || events[1].Type != eventBackupFailed {
		t.Fatal("expected two failures and no event for rejected backup")
	}
}

func TestControlActionSuccessCodes(t *testing.T) {
	ok := func() error { return nil }
	mux := newControlMux(controlHandlers{onBackup: ok, onDataUpdate: ok})
	for path, want := range map[string]int{"/backup": http.StatusOK, "/data/update": http.StatusAccepted} {
		resp := httptest.NewRecorder()
		mux.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, path, nil))
		if resp.Code != want {
			t.Errorf("%s returned %d, want %d", path, resp.Code, want)
		}
	}
}
