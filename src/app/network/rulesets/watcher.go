package rulesets

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	fsnotify "github.com/fsnotify/fsnotify"

	watcher "github.com/SaltyMonkey/justclash-go/src/internal/watcher"
)

const defaultDebounce = 250 * time.Millisecond

// Watcher monitors ruleset directories via fsnotify and supports updating
// the active Ref set in place during reload without restarting its goroutine.
// Events for the same ruleset are debounced to coalesce multi-write updates.
type Watcher struct {
	rulesWorkdirPath string
	onUpdate         func(ref Ref, filePath string)
	debounce         time.Duration

	mu        sync.RWMutex
	w         *watcher.Watcher
	watchDirs map[string]struct{}
	byPath    map[string]Ref
	byBase    map[string]Ref
	timers    map[string]*time.Timer
	closed    bool
}

// NewWatcher creates a watcher rooted at rulesWorkdirPath.
func NewWatcher(rulesWorkdirPath string, onUpdate func(ref Ref, filePath string)) (*Watcher, error) {
	if err := os.MkdirAll(rulesWorkdirPath, 0o755); err != nil {
		return nil, fmt.Errorf("create rules workdir %q: %w", rulesWorkdirPath, err)
	}
	root := resolveRealPath(rulesWorkdirPath)
	w, err := watcher.New(root)
	if err != nil {
		return nil, err
	}
	return &Watcher{
		rulesWorkdirPath: rulesWorkdirPath,
		onUpdate:         onUpdate,
		debounce:         defaultDebounce,
		w:                w,
		watchDirs:        map[string]struct{}{root: {}},
		byPath:           make(map[string]Ref),
		byBase:           make(map[string]Ref),
		timers:           make(map[string]*time.Timer),
	}, nil
}

// SetRefs replaces the tracked rulesets and updates watched directories incrementally.
func (rw *Watcher) SetRefs(refs []Ref) error {
	rw.mu.Lock()
	defer rw.mu.Unlock()

	root := resolveRealPath(rw.rulesWorkdirPath)
	desiredDirs := map[string]struct{}{root: {}}
	activeNames := make(map[string]struct{}, len(refs))
	byPath := make(map[string]Ref, len(refs))
	byBase := make(map[string]Ref, len(refs))

	for _, ref := range refs {
		activeNames[ref.Name] = struct{}{}
		filePath := FilePath(ref, rw.rulesWorkdirPath)
		resolvedFile := resolveRealPath(filePath)
		byPath[resolvedFile] = ref
		byBase[filepath.Base(filePath)] = ref
		if filepath.IsAbs(ref.Source) {
			parent := filepath.Dir(ref.Source)
			if info, err := os.Stat(parent); err == nil && info.IsDir() {
				desiredDirs[resolveRealPath(parent)] = struct{}{}
			}
		}
	}

	for dir := range desiredDirs {
		if _, exists := rw.watchDirs[dir]; exists {
			continue
		}
		if err := rw.w.Add(dir); err != nil {
			return err
		}
		rw.watchDirs[dir] = struct{}{}
	}
	for dir := range rw.watchDirs {
		if _, needed := desiredDirs[dir]; needed {
			continue
		}
		_ = rw.w.Remove(dir)
		delete(rw.watchDirs, dir)
	}

	for name, t := range rw.timers {
		if _, active := activeNames[name]; active {
			continue
		}
		t.Stop()
		delete(rw.timers, name)
	}
	rw.byPath = byPath
	rw.byBase = byBase
	return nil
}

// Most events already use the path indexed by SetRefs. Resolve aliases outside the lock.
func (rw *Watcher) eventPath(name string) string {
	path := filepath.Clean(name)
	rw.mu.RLock()
	_, known := rw.byPath[path]
	rw.mu.RUnlock()
	if known {
		return path
	}
	return resolveRealPath(name)
}

// Run blocks delivering debounced matching filesystem events until ctx is canceled or an fsnotify error occurs.
func (rw *Watcher) Run(ctx context.Context) error {
	defer rw.stopAllTimers()

	const updateMask = fsnotify.Create | fsnotify.Write | fsnotify.Rename
	return rw.w.Run(ctx, func(ev fsnotify.Event) {
		if ev.Op&updateMask == 0 || ev.Name == "" {
			return
		}
		resolved := rw.eventPath(ev.Name)

		rw.mu.Lock()
		if rw.closed {
			rw.mu.Unlock()
			return
		}
		ref, ok := rw.byPath[resolved]
		if !ok {
			ref, ok = rw.byBase[filepath.Base(ev.Name)]
		}
		if !ok || rw.onUpdate == nil {
			rw.mu.Unlock()
			return
		}
		rw.scheduleUpdate(ctx, ref)
		rw.mu.Unlock()
	})
}

// scheduleUpdate must be called with rw.mu held.
func (rw *Watcher) scheduleUpdate(ctx context.Context, ref Ref) {
	if prev := rw.timers[ref.Name]; prev != nil {
		prev.Stop()
	}
	workdir := rw.rulesWorkdirPath
	onUpdate := rw.onUpdate
	var t *time.Timer
	t = time.AfterFunc(rw.debounce, func() {
		if ctx.Err() != nil {
			return
		}
		rw.mu.Lock()
		// Ignore stale callbacks whose timer was already replaced or cleared.
		if rw.closed || rw.timers[ref.Name] != t {
			rw.mu.Unlock()
			return
		}
		delete(rw.timers, ref.Name)
		rw.mu.Unlock()

		filePath := FilePath(ref, workdir)
		if info, err := os.Stat(filePath); err != nil || info.IsDir() {
			return
		}
		onUpdate(ref, filePath)
	})
	rw.timers[ref.Name] = t
}

func (rw *Watcher) stopAllTimers() {
	rw.mu.Lock()
	defer rw.mu.Unlock()
	for k, t := range rw.timers {
		t.Stop()
		delete(rw.timers, k)
	}
}

// Close stops watching, cancels pending debounce timers, and releases the underlying fsnotify descriptor.
func (rw *Watcher) Close() error {
	rw.mu.Lock()
	rw.closed = true
	for k, t := range rw.timers {
		t.Stop()
		delete(rw.timers, k)
	}
	rw.mu.Unlock()
	return rw.w.Close()
}

// Watch watches rulesWorkdirPath and parent directories of any absolute ruleset paths
// until ctx is canceled.
func Watch(
	ctx context.Context,
	rulesWorkdirPath string,
	refs []Ref,
	onUpdate func(ref Ref, filePath string),
) error {
	if len(refs) == 0 {
		return nil
	}
	rw, err := NewWatcher(rulesWorkdirPath, onUpdate)
	if err != nil {
		return err
	}
	defer rw.Close()
	if err := rw.SetRefs(refs); err != nil {
		return err
	}
	return rw.Run(ctx)
}

func resolveRealPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(path)
}
