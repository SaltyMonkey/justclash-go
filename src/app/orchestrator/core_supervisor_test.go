package orchestrator

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

func TestRecoverCoreDuringBackoff(t *testing.T) {
	networkErr := errors.New("network apply failed")
	for _, tc := range []struct {
		name        string
		change      func(*Orchestrator)
		keepRunning bool
		wantErr     bool
	}{
		{"new start", func(o *Orchestrator) { o.coreStartedAt = time.Now() }, true, false},
		{"spec removed", func(o *Orchestrator) { o.currentCoreSpec = nil }, false, true},
		{"stop requested", func(o *Orchestrator) { o.requestStop(nil) }, false, false},
		{"network failure", func(o *Orchestrator) { o.requestStop(networkErr) }, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				startedAt := time.Now()
				ctx, cancel := context.WithCancelCause(t.Context())
				defer cancel(nil)
				o := &Orchestrator{
					cancelRun:       cancel,
					log:             logging.New(logging.Options{Procd: true}),
					coreStartedAt:   startedAt,
					currentCoreSpec: &coreProcessSpec{},
				}
				o.setStatusState("running")
				restarts := 1
				var keepRunning bool
				var err error
				go func() {
					keepRunning, err = o.recoverCore(ctx, startedAt, eventCoreExited, &restarts, 4)
				}()
				synctest.Wait()
				if !o.mu.TryLock() {
					t.Fatal("control operations blocked during backoff")
				}
				events := o.events.snapshot(0)
				if len(events) != 2 || events[0].Type != eventCoreExited || events[1].Type != eventCoreRecoveryScheduled || events[1].Attempt != 2 {
					t.Error("missing backoff events")
				}
				time.Sleep(time.Millisecond)
				tc.change(o)
				o.mu.Unlock()
				if ctx.Err() == nil {
					time.Sleep(retryBackoff(2))
				}
				synctest.Wait()

				if ctx.Err() != nil && err != stopCause(ctx) {
					t.Fatal("recovery lost the shutdown cause")
				}
				if keepRunning != tc.keepRunning || (err != nil) != tc.wantErr {
					t.Fatalf("keepRunning=%v, error=%v", keepRunning, err)
				}
				if tc.keepRunning && o.events.snapshot(1)[0].Type != eventCoreRecoveryCancelled {
					t.Fatal("missing superseded recovery event")
				}
				status := o.statusSnapshot()
				if restarts != 1 || status.Restarts != 0 {
					t.Fatalf("skipped recovery consumed a retry: attempts=%d, restarts=%d", restarts, status.Restarts)
				}
				if (status.State == "running") != tc.keepRunning {
					t.Fatalf("unexpected state %q", status.State)
				}
			})
		})
	}
}

func TestRecoverCoreStaleExitAtRetryLimit(t *testing.T) {
	startedAt := time.Now()
	o := &Orchestrator{coreStartedAt: startedAt.Add(time.Millisecond), currentCoreSpec: &coreProcessSpec{}}
	o.setStatusState("running")
	restarts := 2
	keepRunning, err := o.recoverCore(context.Background(), startedAt, eventCoreExited, &restarts, 3)
	if !keepRunning || err != nil || restarts != 2 || o.statusSnapshot().State != "running" {
		t.Fatal("stale exit affected the newer core")
	}
}
