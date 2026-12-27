package watcher

import (
	"context"
	"fmt"

	fsnotify "github.com/fsnotify/fsnotify"
)

// Watcher wraps fsnotify.Watcher with context-aware event delivery.
type Watcher struct {
	inner *fsnotify.Watcher
}

// New creates a watcher and registers each provided path.
func New(paths ...string) (*Watcher, error) {
	inner, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, fmt.Errorf("create fsnotify watcher: %w", err)
	}

	w := &Watcher{inner: inner}
	for _, path := range paths {
		if err := w.Add(path); err != nil {
			_ = w.Close()
			return nil, err
		}
	}
	return w, nil
}

// Add starts watching the specified file or directory path.
func (w *Watcher) Add(path string) error {
	if err := w.inner.Add(path); err != nil {
		return fmt.Errorf("watch path %q: %w", path, err)
	}
	return nil
}

// Remove stops watching the specified file or directory path.
func (w *Watcher) Remove(path string) error {
	if err := w.inner.Remove(path); err != nil {
		return fmt.Errorf("unwatch path %q: %w", path, err)
	}
	return nil
}

// Run forwards filesystem events to onEvent until ctx is canceled or an error occurs.
func (w *Watcher) Run(ctx context.Context, onEvent func(fsnotify.Event)) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case event, ok := <-w.inner.Events:
			if !ok {
				return nil
			}
			if onEvent != nil {
				onEvent(event)
			}
		case err, ok := <-w.inner.Errors:
			if !ok {
				return nil
			}
			return fmt.Errorf("fsnotify error: %w", err)
		}
	}
}

// Close releases the underlying fsnotify watcher.
func (w *Watcher) Close() error {
	return w.inner.Close()
}
