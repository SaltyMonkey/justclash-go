package rulesets

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestEventPathPrefersIndexAndResolvesAliases(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	alias := filepath.Join(dir, "alias")
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, alias); err != nil {
		const privilegeNotHeld = syscall.Errno(1314)
		if runtime.GOOS == "windows" && errors.Is(err, privilegeNotHeld) {
			t.Skip("creating symlinks requires Windows Developer Mode or symlink privileges")
		}
		t.Fatal(err)
	}
	rw := &Watcher{byPath: map[string]Ref{alias: {Name: "known"}}}
	if got := rw.eventPath(alias); got != alias {
		t.Fatal("indexed path was resolved again")
	}
	delete(rw.byPath, alias)
	if got := rw.eventPath(alias); got != resolveRealPath(target) {
		t.Fatal("unindexed alias did not resolve to the target")
	}
}

func TestSetRefsStopsRemovedTimers(t *testing.T) {
	rw, err := NewWatcher(t.TempDir(), func(Ref, string) {})
	if err != nil {
		t.Fatal(err)
	}
	defer rw.Close()

	keep := Ref{Name: "keep", Source: "keep.txt"}
	drop := Ref{Name: "drop", Source: "drop.txt"}
	if err := rw.SetRefs([]Ref{keep, drop}); err != nil {
		t.Fatal(err)
	}

	tKeep := time.NewTimer(time.Hour)
	tDrop := time.NewTimer(time.Hour)
	defer tKeep.Stop()
	defer tDrop.Stop()
	rw.mu.Lock()
	rw.timers[keep.Name] = tKeep
	rw.timers[drop.Name] = tDrop
	rw.mu.Unlock()

	if err := rw.SetRefs([]Ref{keep}); err != nil {
		t.Fatal(err)
	}

	rw.mu.Lock()
	_, hasKeep := rw.timers[keep.Name]
	_, hasDrop := rw.timers[drop.Name]
	rw.mu.Unlock()
	if !hasKeep || hasDrop {
		t.Fatalf("unexpected timers after SetRefs: hasKeep=%t hasDrop=%t", hasKeep, hasDrop)
	}
	if tDrop.Stop() {
		t.Fatal("expected removed ref timer to be stopped by SetRefs")
	}
}

func TestStaleTimerDoesNotClearReplacementOrFire(t *testing.T) {
	dir := t.TempDir()
	ref := Ref{Name: "rules", Source: "rules.txt"}
	if err := os.WriteFile(filepath.Join(dir, ref.Source), []byte("1.1.1.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	rw, err := NewWatcher(dir, func(Ref, string) {
		calls.Add(1)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rw.Close()
	rw.debounce = 10 * time.Millisecond

	// Hold rw.mu past the first timer's deadline so t1 fires and blocks on rw.mu,
	// reproducing the race where a replacement timer is installed before t1 runs.
	rw.mu.Lock()
	rw.scheduleUpdate(context.Background(), ref)
	time.Sleep(40 * time.Millisecond)
	t2 := time.NewTimer(time.Hour)
	defer t2.Stop()
	rw.timers[ref.Name] = t2
	rw.mu.Unlock()

	time.Sleep(30 * time.Millisecond)
	rw.mu.Lock()
	got := rw.timers[ref.Name]
	rw.mu.Unlock()
	if got != t2 {
		t.Fatal("stale timer deleted or overwrote replacement timer")
	}
	if calls.Load() != 0 {
		t.Fatalf("expected stale timer not to call onUpdate, got %d call(s)", calls.Load())
	}
}
