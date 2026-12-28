package openwrt

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	nftables "github.com/SaltyMonkey/justclash-go/src/app/network/openwrt/nftables"
	rulesets "github.com/SaltyMonkey/justclash-go/src/app/network/rulesets"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

type fakeRulesetWatcher struct {
	runFn     func(ctx context.Context) error
	setRefsFn func(refs []rulesets.Ref) error

	mu     sync.Mutex
	closed bool
	refs   []rulesets.Ref
}

func (f *fakeRulesetWatcher) SetRefs(refs []rulesets.Ref) error {
	if f.setRefsFn != nil {
		if err := f.setRefsFn(refs); err != nil {
			return err
		}
	}
	f.mu.Lock()
	f.refs = slices.Clone(refs)
	f.mu.Unlock()
	return nil
}

func (f *fakeRulesetWatcher) Run(ctx context.Context) error {
	if f.runFn != nil {
		return f.runFn(ctx)
	}
	<-ctx.Done()
	return ctx.Err()
}

func (f *fakeRulesetWatcher) Close() error {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	return nil
}

func (f *fakeRulesetWatcher) isClosed() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

func newTestManager() *Manager {
	return New(logging.New(logging.Options{Procd: true}))
}

func TestRulesetWatcherRestartsAndSyncs(t *testing.T) {
	m := newTestManager()
	m.watcherBackoffs = []time.Duration{time.Millisecond}

	first := &fakeRulesetWatcher{
		runFn: func(context.Context) error { return errors.New("fsnotify overflow") },
	}
	restarted := make(chan struct{})
	synced := make(chan map[string]rulesetFileStamp, 1)
	var second *fakeRulesetWatcher

	var calls int
	m.watcherFactory = func(_ context.Context, workdir string, refs []rulesets.Ref) (rulesetWatcherHandle, error) {
		calls++
		if calls == 1 {
			return first, nil
		}
		second = &fakeRulesetWatcher{}
		close(restarted)
		return second, nil
	}
	m.watcherSync = func(_ context.Context, cfg *nftables.Config, before map[string]rulesetFileStamp) {
		if cfg.RulesWorkdirPath != "/tmp/rules" || len(cfg.Rulesets) != 1 || cfg.Rulesets[0].Name != "r1" {
			t.Errorf("unexpected sync config: %+v", cfg)
		}
		synced <- before
	}

	cfg := &nftables.Config{
		TableName:        "justclash_tproxy",
		ApplyChanges:     true,
		RulesWorkdirPath: "/tmp/rules",
		Rulesets:         []rulesets.Ref{{Name: "r1", Source: "https://example.com/r1"}},
	}
	if err := m.reconcileWatcher(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	defer m.StopWatcher()

	select {
	case <-restarted:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for watcher restart")
	}
	select {
	case before := <-synced:
		if before != nil {
			t.Fatalf("expected nil before stamps on restart sync, got %v", before)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for sync after restart")
	}

	if !first.isClosed() {
		t.Fatal("expected failed watcher to be closed")
	}
	m.StopWatcher()
	m.watcherMu.Lock()
	active := m.rulesetWatcher
	cancel := m.watcherCancel
	m.watcherMu.Unlock()
	if active != nil || cancel != nil {
		t.Fatal("expected watcher cleared after StopWatcher")
	}
	if second == nil || !second.isClosed() {
		t.Fatal("expected restarted watcher closed by StopWatcher")
	}
}

func TestReconcileWatcherWorkdirChangeDuringBackoff(t *testing.T) {
	m := newTestManager()
	m.watcherBackoffs = []time.Duration{500 * time.Millisecond}

	firstExited := make(chan struct{})
	first := &fakeRulesetWatcher{
		runFn: func(context.Context) error {
			defer close(firstExited)
			return errors.New("boom")
		},
	}
	var mu sync.Mutex
	var workdirs []string
	m.watcherFactory = func(_ context.Context, workdir string, _ []rulesets.Ref) (rulesetWatcherHandle, error) {
		mu.Lock()
		workdirs = append(workdirs, workdir)
		mu.Unlock()
		if len(workdirs) == 1 {
			return first, nil
		}
		return &fakeRulesetWatcher{}, nil
	}
	m.watcherSync = func(context.Context, *nftables.Config, map[string]rulesetFileStamp) {}

	oldCfg := &nftables.Config{
		TableName:        "justclash_tproxy",
		ApplyChanges:     true,
		RulesWorkdirPath: "/tmp/old",
		Rulesets:         []rulesets.Ref{{Name: "r1", Source: "https://example.com/r1"}},
	}
	if err := m.reconcileWatcher(t.Context(), oldCfg); err != nil {
		t.Fatal(err)
	}
	defer m.StopWatcher()

	select {
	case <-firstExited:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for first watcher failure")
	}
	// Wait until the loop clears m.rulesetWatcher while sleeping in backoff.
	deadline := time.Now().Add(time.Second)
	for {
		m.watcherMu.Lock()
		sleeping := m.rulesetWatcher == nil && m.watcherCancel != nil
		m.watcherMu.Unlock()
		if sleeping {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("watcher did not enter backoff state")
		}
		time.Sleep(time.Millisecond)
	}

	newCfg := &nftables.Config{
		TableName:        "justclash_tproxy",
		ApplyChanges:     true,
		RulesWorkdirPath: "/tmp/new",
		Rulesets:         []rulesets.Ref{{Name: "r1", Source: "https://example.com/r1"}},
	}
	if err := m.reconcileWatcher(t.Context(), newCfg); err != nil {
		t.Fatal(err)
	}
	m.watcherMu.Lock()
	gotWorkdir := m.watcherWorkdir
	m.watcherMu.Unlock()
	if gotWorkdir != "/tmp/new" {
		t.Fatalf("expected workdir /tmp/new, got %q", gotWorkdir)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(workdirs, []string{"/tmp/old", "/tmp/new"}) {
		t.Fatalf("unexpected workdirs: %v", workdirs)
	}
}

func TestReconcileWatcherSetRefsFailureKeepsOldRefs(t *testing.T) {
	m := newTestManager()
	failNext := false
	fake := &fakeRulesetWatcher{
		setRefsFn: func([]rulesets.Ref) error {
			if failNext {
				return errors.New("watch limit reached")
			}
			return nil
		},
	}
	m.watcherFactory = func(context.Context, string, []rulesets.Ref) (rulesetWatcherHandle, error) {
		return fake, nil
	}

	initialRefs := []rulesets.Ref{{Name: "r1", Source: "https://example.com/r1"}}
	cfg := &nftables.Config{
		TableName:        "justclash_tproxy",
		ApplyChanges:     true,
		RulesWorkdirPath: "/tmp/rules",
		Rulesets:         initialRefs,
	}
	if err := m.reconcileWatcher(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	defer m.StopWatcher()

	failNext = true
	nextCfg := &nftables.Config{
		TableName:        "justclash_tproxy",
		ApplyChanges:     true,
		RulesWorkdirPath: "/tmp/rules",
		Rulesets:         []rulesets.Ref{{Name: "r2", Source: "https://example.com/r2"}},
	}
	if err := m.reconcileWatcher(t.Context(), nextCfg); err == nil {
		t.Fatal("expected SetRefs error")
	}

	m.watcherMu.Lock()
	gotRefs := slices.Clone(m.watcherRefs)
	m.watcherMu.Unlock()
	if !slices.Equal(gotRefs, initialRefs) {
		t.Fatalf("expected old refs %+v preserved after SetRefs error, got %+v", initialRefs, gotRefs)
	}
}
