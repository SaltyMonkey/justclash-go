package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	nl "github.com/vishvananda/netlink"
)

func TestControllerIPWatcherResubscribesAndChecksNow(t *testing.T) {
	var mu sync.Mutex
	curIP := "10.0.0.1"
	var logs []string
	var changes []string
	resubscribed := make(chan struct{})
	var calls int

	w := newControllerIPWatcher("br-lan", "10.0.0.1", func(iface, oldIP, newIP string) {
		mu.Lock()
		changes = append(changes, fmt.Sprintf("%s:%s->%s", iface, oldIP, newIP))
		mu.Unlock()
	})
	w.retryBackoffs = []time.Duration{time.Millisecond}
	w.lookupIndexFn = func(string) int { return 2 }
	w.resolveFn = func(string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		return curIP, nil
	}
	w.onLog = func(_ bool, format string, args ...any) {
		mu.Lock()
		logs = append(logs, fmt.Sprintf(format, args...))
		mu.Unlock()
	}
	w.subscribeFn = func(ch chan<- nl.AddrUpdate, _ <-chan struct{}, onErr func(error)) error {
		mu.Lock()
		calls++
		call := calls
		mu.Unlock()
		if call == 1 {
			mu.Lock()
			curIP = "10.0.0.2"
			mu.Unlock()
			onErr(errors.New("ENOBUFS"))
			close(ch)
			return nil
		}
		close(resubscribed)
		return nil
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- w.Run(ctx)
	}()

	select {
	case <-resubscribed:
	case <-time.After(time.Second):
		cancel()
		t.Fatal("timed out waiting for controller IP watcher resubscribe")
	}

	deadline := time.Now().Add(time.Second)
	for {
		mu.Lock()
		n := len(changes)
		mu.Unlock()
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("timed out waiting for checkNow callback after resubscribe")
		}
		time.Sleep(time.Millisecond)
	}

	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(changes) != 1 || changes[0] != "br-lan:10.0.0.1->10.0.0.2" {
		t.Fatalf("unexpected IP changes: %v", changes)
	}
	joined := strings.Join(logs, "\n")
	if !strings.Contains(joined, "ENOBUFS") || !strings.Contains(joined, "resubscribing") {
		t.Fatalf("expected ENOBUFS and resubscribing logs, got:\n%s", joined)
	}
}
