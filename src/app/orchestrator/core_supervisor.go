package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	process "github.com/SaltyMonkey/justclash-go/src/internal/process"
)

type coreInstance struct {
	gen       uint64
	proc      *process.Running
	startedAt time.Time
	healthy   bool
	logWriter io.WriteCloser
	logDone   <-chan struct{}
}

type coreHealthResult struct {
	gen uint64
	err error
}

func retryBackoff(failureCount int) time.Duration {
	backoffs := policy.CoreRetryBackoffs()
	if failureCount <= 1 {
		return backoffs[0]
	}
	idx := failureCount - 1
	if idx >= len(backoffs) {
		idx = len(backoffs) - 1
	}
	return backoffs[idx]
}

// recoverCore returns whether the supervisor should keep running. A newer
// start supersedes recovery without consuming a retry. The caller handles shutdown.
func (o *Orchestrator) recoverCore(
	ctx context.Context,
	failedGen uint64,
	startedAt time.Time,
	failure EventType,
	maxAttempts int,
) (bool, error) {
	recoveryStart := time.Now()
	uptime := recoveryStart.Sub(startedAt)
	reason := "exited unexpectedly"
	if failure == eventCoreUnresponsive {
		reason = "became unresponsive"
	}

	o.mu.Lock()
	if ctx.Err() != nil || o.stopRequested.Load() {
		o.setStatusState("stopping")
		o.mu.Unlock()
		return false, stopCause(ctx)
	}
	if o.nextCoreGen != failedGen {
		o.mu.Unlock()
		return true, nil
	}
	shouldReset := uptime >= policy.CoreHealthyThreshold
	if failure == eventCoreUnresponsive {
		shouldReset = o.core != nil && o.core.healthy
		o.stopCoreLocked(context.Background())
	}
	attempt := o.coreRestarts + 1
	if shouldReset {
		attempt = 1
	}
	o.recordEvent(Event{Type: failure})
	if o.currentCoreSpec == nil || attempt >= maxAttempts {
		if attempt >= maxAttempts {
			o.recordEvent(Event{Type: eventCoreRestartLimit})
		} else {
			o.recordEvent(Event{Type: eventCoreRecoveryFailed, Reason: "no_active_spec"})
		}
		o.setStatusState("stopping")
		o.mu.Unlock()
		o.log.Errorf("Mihomo %s after %d attempt(s); shutting down", reason, attempt)
		err := fmt.Errorf("mihomo %s", reason)
		if attempt >= maxAttempts {
			return false, &exitError{reason: "core_restart_limit", err: err}
		}
		return false, err
	}
	o.recordEvent(Event{Type: eventCoreRecoveryScheduled, Attempt: attempt})
	o.mu.Unlock()

	delay := retryBackoff(attempt)
	o.log.Warnf("Mihomo %s (uptime %s); restarting in %s (attempt %d/%d)", reason, uptime.Round(time.Second), delay, attempt+1, maxAttempts)
	timer := time.NewTimer(delay)
	select {
	case <-ctx.Done():
		timer.Stop()
		o.setStatusState("stopping")
		return false, stopCause(ctx)
	case <-timer.C:
	}
	// A control request may have already restarted the core during backoff.
	o.mu.Lock()
	defer o.mu.Unlock()
	if ctx.Err() != nil || o.stopRequested.Load() {
		o.setStatusState("stopping")
		return false, stopCause(ctx)
	}
	if o.nextCoreGen != failedGen {
		o.recordEvent(Event{Type: eventCoreRecoveryCancelled, Attempt: attempt, Reason: "core_replaced"})
		return true, nil
	}
	if o.currentCoreSpec == nil {
		o.recordEvent(Event{Type: eventCoreRecoveryFailed, Attempt: attempt, Reason: "no_active_spec"})
		o.setStatusState("stopping")
		return false, errors.New("no active mihomo core spec")
	}
	o.coreRestarts = attempt
	o.recordCoreRestart()
	if restartErr := o.restartCoreLocked(ctx, *o.currentCoreSpec); restartErr != nil {
		// Backoff covers failures of a running core. If we cannot start a new
		// process, let Run shut down immediately so network cleanup can begin.
		o.setStatusState("stopping")
		o.log.Errorf("Failed to restart mihomo: %v", restartErr)
		o.recordEvent(Event{Type: eventCoreRecoveryFailed, Attempt: attempt, Reason: "start_failed", DurationMS: time.Since(recoveryStart).Milliseconds()})
		return false, restartErr
	}
	o.recordEvent(Event{Type: eventCoreRecovered, Attempt: attempt, DurationMS: time.Since(recoveryStart).Milliseconds()})
	return true, nil
}

func (o *Orchestrator) coreDoneLocked() <-chan struct{} {
	if o.core == nil || o.core.proc == nil {
		return nil
	}
	return o.core.proc.Done()
}

func (o *Orchestrator) signalHealthReset() {
	if o.healthResetCh == nil {
		return
	}
	select {
	case o.healthResetCh <- struct{}{}:
	default:
	}
}

func (o *Orchestrator) restartCurrentCoreLocked(ctx context.Context) error {
	if o.currentCoreSpec == nil {
		return errors.New("no active mihomo core spec")
	}
	if err := o.restartCoreLocked(ctx, *o.currentCoreSpec); err != nil {
		return err
	}
	o.coreRestarts = 0
	return nil
}

func (o *Orchestrator) restartCoreLocked(ctx context.Context, spec coreProcessSpec) error {
	o.stopCoreLocked(ctx)
	_ = os.Remove(o.opts.CoreUnixSocketPath)

	logWriter, logDone := o.log.MihomoWriter()
	proc, err := process.Start(ctx, process.StartSpec{
		Path:     o.opts.CorePath,
		Args:     []string{"-d", o.opts.WorkdirPath, "-f", o.opts.OutputConfigPath},
		Dir:      o.opts.WorkdirPath,
		Env:      spec.env(),
		UnsetEnv: []string{"GOMEMLIMIT", "GOGC", "GOMAXPROCS"},
		Stdout:   logWriter,
		Stderr:   logWriter,
	})
	if err != nil {
		_ = logWriter.Close()
		<-logDone
		return &exitError{reason: "core_start_failure", err: fmt.Errorf("start mihomo: %w", err)}
	}
	o.nextCoreGen++
	o.core = &coreInstance{
		gen:       o.nextCoreGen,
		proc:      proc,
		startedAt: time.Now(),
		logWriter: logWriter,
		logDone:   logDone,
	}
	o.setStatusMihomoPID(proc.PID())
	o.signalHealthReset()
	o.recordEvent(Event{Type: eventCoreStarted})
	o.log.Infof("Started mihomo (PID %d)", proc.PID())
	return nil
}

func (o *Orchestrator) stopCoreLocked(ctx context.Context) {
	inst := o.core
	o.core = nil
	o.setStatusMihomoPID(0)
	if inst == nil {
		return
	}
	if inst.proc != nil {
		stopCtx, cancel := context.WithTimeout(ctx, policy.CoreStopTimeout)
		// Known risk, expected to be very rare: Stop can fail before Done closes.
		// We still drop the process handle, so a restart could overlap the old core.
		// If observed, require confirmed exit before starting another instance.
		_ = inst.proc.Stop(stopCtx, policy.CoreStopGrace)
		cancel()
	}
	if inst.logWriter != nil {
		_ = inst.logWriter.Close()
		if inst.logDone != nil {
			<-inst.logDone
		}
	}
}
