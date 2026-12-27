package watcher

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	fsnotify "github.com/fsnotify/fsnotify"
)

func TestWatcherReceivesWriteEvent(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "config.txt")

	w, err := New(dir)
	if err != nil {
		t.Fatalf("New() failed: %v", err)
	}
	defer w.Close()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	events := make(chan fsnotify.Event, 4)
	done := make(chan error, 1)
	go func() {
		done <- w.Run(ctx, func(ev fsnotify.Event) {
			events <- ev
		})
	}()

	if err := os.WriteFile(file, []byte("hello"), 0o600); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-events:
			if filepath.Clean(ev.Name) == filepath.Clean(file) {
				cancel()
				if err := <-done; !errors.Is(err, context.Canceled) {
					t.Fatalf("Run() error = %v, want context.Canceled", err)
				}
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for fsnotify event")
		}
	}
}
