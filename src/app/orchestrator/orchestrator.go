package orchestrator

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	config "github.com/SaltyMonkey/justclash-go/src/app/config"
	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	core "github.com/SaltyMonkey/justclash-go/src/app/core"
	network "github.com/SaltyMonkey/justclash-go/src/app/network"
	preflight "github.com/SaltyMonkey/justclash-go/src/app/preflight"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
	process "github.com/SaltyMonkey/justclash-go/src/internal/process"
)

// Orchestrator supervises Mihomo, nftables, policy routing, dnsmasq, and the live ruleset watcher.
type Orchestrator struct {
	opts    Options
	log     *logging.Logger
	network network.Manager
	events  eventHistory

	mu              sync.Mutex
	nextCoreGen     uint64
	core            *coreInstance
	coreRestarts    int
	healthResetCh   chan struct{}
	ctrlWatcher     *controllerIPWatcher
	ctrlWatchCancel context.CancelFunc
	linkWatcher     *interfaceLinkWatcher
	linkWatchCancel context.CancelFunc
	currentCoreSpec *coreProcessSpec

	cancelRun         context.CancelCauseFunc
	stopRequested     atomic.Bool
	dataUpdateRunning atomic.Bool
	dataReloadPending bool // guarded by mu, cleared only after a successful reconcile
	backupRunning     atomic.Bool
	statusMu          sync.RWMutex
	status            Status
	coreStatusStart   time.Time
}

// New creates an Orchestrator using opts (filling missing paths from DefaultOptions).
func New(opts Options) *Orchestrator {
	def := DefaultOptions()
	opts.ConfigPath = cmp.Or(opts.ConfigPath, def.ConfigPath)
	opts.CorePath = cmp.Or(opts.CorePath, def.CorePath)
	opts.WorkdirPath = cmp.Or(opts.WorkdirPath, def.WorkdirPath)
	opts.RulesWorkdirPath = cmp.Or(opts.RulesWorkdirPath, def.RulesWorkdirPath)
	opts.CacheDBPath = cmp.Or(opts.CacheDBPath, def.CacheDBPath)
	opts.PersistentRulesPath = cmp.Or(opts.PersistentRulesPath, def.PersistentRulesPath)
	opts.PersistentCachePath = cmp.Or(opts.PersistentCachePath, def.PersistentCachePath)
	opts.OutputConfigPath = cmp.Or(opts.OutputConfigPath, def.OutputConfigPath)
	opts.StatePath = cmp.Or(opts.StatePath, def.StatePath)
	opts.CoreUnixSocketPath = cmp.Or(opts.CoreUnixSocketPath, def.CoreUnixSocketPath)
	opts.ControlSocketPath = cmp.Or(opts.ControlSocketPath, def.ControlSocketPath)
	opts.DashboardPath = cmp.Or(opts.DashboardPath, def.DashboardPath)
	opts.RulesetsFile = cmp.Or(opts.RulesetsFile, def.RulesetsFile)
	opts.UserRulesetsFile = cmp.Or(opts.UserRulesetsFile, def.UserRulesetsFile)
	opts.BlockRulesetsFile = cmp.Or(opts.BlockRulesetsFile, def.BlockRulesetsFile)
	opts.UserBlockRulesetsFile = cmp.Or(opts.UserBlockRulesetsFile, def.UserBlockRulesetsFile)
	opts.UserAgentsFile = cmp.Or(opts.UserAgentsFile, def.UserAgentsFile)
	opts.DoHFile = cmp.Or(opts.DoHFile, def.DoHFile)
	opts.ResolvConfPath = cmp.Or(opts.ResolvConfPath, def.ResolvConfPath)
	log := opts.Logger
	if log == nil {
		log = logging.NewDefaultForContext(constants.ProgName, opts.Procd, policy.MaxMihomoLogLineBytes)
	}
	return &Orchestrator{
		opts:          opts,
		log:           log,
		network:       network.New(log),
		healthResetCh: make(chan struct{}, 1),
	}
}

// requestStop can run with o.mu held. Run owns cleanup after the lock is released.
func (o *Orchestrator) requestStop(cause error) {
	if !o.stopRequested.CompareAndSwap(false, true) {
		return
	}
	o.setStatusState("stopping")
	o.cancelRun(cause)
}

// Ordinary cancellation (including POST /stop) is a successful shutdown.
func stopCause(ctx context.Context) error {
	cause := context.Cause(ctx)
	if cause == context.Canceled || cause == context.DeadlineExceeded {
		return nil
	}
	return cause
}

// Run starts all subsystems and keeps reconciling on SIGHUP or POST /reload until stopped.
func (o *Orchestrator) Run(ctx context.Context) error {
	if running, reason, err := preflight.CheckAlreadyRunning(o.opts.CorePath, os.Getpid()); err != nil {
		return err
	} else if running {
		return errors.New(reason)
	}

	runCtx, cancelRun := context.WithCancelCause(ctx)
	defer cancelRun(nil)

	o.cancelRun = cancelRun
	o.stopRequested.Store(false)
	o.initStatus()

	// Open control.sock before boot delays and initial reconcile so `stop` and `GET /status`
	// work immediately instead of racing into fallback cleanup during startup.
	runControl := func(label string, fn func() error) func() error {
		return func() error {
			if o.stopRequested.Load() || o.statusSnapshot().State != "running" {
				return errControlNotReady
			}
			o.log.Info(label)
			o.mu.Lock()
			defer o.mu.Unlock()
			if o.stopRequested.Load() || o.statusSnapshot().State != "running" {
				return errControlNotReady
			}
			return fn()
		}
	}
	readRedacted := func(readFn func() (string, error), freeMem bool) func() (string, error) {
		return func() (string, error) {
			if o.stopRequested.Load() {
				return "", errControlNotReady
			}
			if freeMem {
				defer debug.FreeOSMemory()
			}
			return readFn()
		}
	}
	srv, ln, err := startControlServer(o.opts.ControlSocketPath, controlHandlers{
		onReload:                runControl("Reload requested", func() error { return o.reloadLocked(runCtx) }),
		onRepair:                runControl("Repair requested", func() error { return o.repairLocked(runCtx) }),
		onCoreRestart:           runControl("Mihomo core restart requested", func() error { return o.restartCurrentCoreLocked(runCtx) }),
		onBypassOn:              runControl("Bypass enable requested", func() error { return o.bypassOnLocked(runCtx) }),
		onBypassOff:             runControl("Bypass disable requested", func() error { return o.bypassOffLocked(runCtx) }),
		onDataUpdate:            func() error { return o.startDataUpdate(runCtx) },
		onBackup:                o.runBackup,
		onConfigServiceRedacted: readRedacted(func() (string, error) { return config.ReadServiceConfig(o.opts.ConfigPath, false) }, false),
		onConfigMihomoRedacted:  readRedacted(func() (string, error) { return config.ReadMihomoConfigRedacted(o.opts.OutputConfigPath) }, true),
		onStop:                  func() { o.requestStop(nil) },
		onStatus:                o.statusSnapshot,
		onEvents:                o.events.snapshot,
	})
	if err != nil {
		return err
	}
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), policy.ControlShutdownTimeout)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
		_ = ln.Close()
		_ = os.Remove(o.opts.ControlSocketPath)
	}()
	// Once the control socket is ours, clean up even if waiting for WAN fails.
	defer o.shutdown(context.Background())

	exitPath := filepath.Join(o.opts.WorkdirPath, paths.LastExitFile)
	if err := os.Remove(exitPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		o.log.Warn("Could not clear previous exit record")
	}
	err = o.runLoop(runCtx)
	o.setStatusState("stopping")
	if saveErr := o.saveLastExit(exitPath, runCtx, err); saveErr != nil {
		o.log.Warn("Could not save exit record")
	}
	return err
}

func (o *Orchestrator) runLoop(runCtx context.Context) error {
	if err := o.applyBootDelays(runCtx); err != nil {
		if o.stopRequested.Load() {
			o.log.Info("Stopping service (stop requested during startup)")
			return stopCause(runCtx)
		}
		return err
	}

	o.network.CompatFixes()

	o.mu.Lock()
	startup, err := o.reconcileLocked(runCtx, true)
	o.mu.Unlock()
	if o.stopRequested.Load() {
		o.log.Info("Stopping service (stop requested during startup)")
		return stopCause(runCtx)
	}
	if err != nil {
		return err
	}
	o.markRunning(startup)

	hupCh := make(chan os.Signal, 1)
	signal.Notify(hupCh, syscall.SIGHUP)
	defer signal.Stop(hupCh)

	maxAttempts := o.opts.coreRestartAttempts()

	var (
		healthFailures int
		lastCoreGen    uint64
		probeInFlight  bool
	)
	healthCh := make(chan coreHealthResult, 1)
	healthTicker := time.NewTicker(policy.CoreHealthInterval)
	defer healthTicker.Stop()

	o.log.Info("Orchestrator is running")
	for {
		o.mu.Lock()
		coreDone := o.coreDoneLocked()
		o.mu.Unlock()

		select {
		case <-runCtx.Done():
			if cause := stopCause(runCtx); cause != nil {
				return cause
			}
			if o.stopRequested.Load() {
				o.log.Info("Stopping service (stop requested)")
			} else {
				o.log.Info("Stopping service (signal received)")
			}
			return nil
		case <-hupCh:
			o.log.Info("Reload requested via SIGHUP")
			o.mu.Lock()
			if runCtx.Err() == nil && !o.stopRequested.Load() {
				if recErr := o.reloadLocked(runCtx); recErr != nil {
					o.log.Errorf("Reload failed: %v", recErr)
				}
			}
			o.mu.Unlock()
		case <-o.healthResetCh:
			healthFailures = 0
			healthTicker.Reset(policy.CoreHealthInterval)
		case <-healthTicker.C:
			if probeInFlight {
				continue
			}
			o.mu.Lock()
			hasSpec := o.currentCoreSpec != nil
			var gen uint64
			var startedAt time.Time
			if o.core != nil {
				gen = o.core.gen
				startedAt = o.core.startedAt
			}
			o.mu.Unlock()
			if !hasSpec || gen == 0 || o.stopRequested.Load() {
				continue
			}
			if time.Since(startedAt) < policy.CoreHealthInterval {
				continue
			}
			probeInFlight = true
			sockPath := o.opts.CoreUnixSocketPath
			go func() {
				err := core.CheckHealth(runCtx, sockPath, policy.CoreHealthTimeout)
				healthCh <- coreHealthResult{gen: gen, err: err}
			}()
		case res := <-healthCh:
			probeInFlight = false
			if runCtx.Err() != nil || o.stopRequested.Load() {
				continue
			}
			o.mu.Lock()
			var startedAt time.Time
			stale := o.core == nil || o.core.gen != res.gen || o.currentCoreSpec == nil
			if !stale {
				startedAt = o.core.startedAt
				if res.err == nil {
					o.core.healthy = true
				}
			}
			o.mu.Unlock()
			if stale {
				continue
			}
			if res.gen != lastCoreGen {
				healthFailures = 0
				lastCoreGen = res.gen
			}
			if res.err != nil {
				healthFailures++
				o.log.Warnf("Mihomo health check failed (%d/%d): %v", healthFailures, policy.CoreHealthMaxFailures, res.err)
				if healthFailures < policy.CoreHealthMaxFailures {
					continue
				}
				healthFailures = 0
				keepRunning, recErr := o.recoverCore(runCtx, res.gen, startedAt, eventCoreUnresponsive, maxAttempts)
				if !keepRunning {
					return recErr
				}
				continue
			}
			if healthFailures > 0 {
				o.log.Infof("Mihomo health check recovered after %d failed attempt(s)", healthFailures)
				healthFailures = 0
			}
		case <-coreDone:
			o.mu.Lock()
			if o.core == nil || o.coreDoneLocked() != coreDone {
				o.mu.Unlock()
				continue
			}
			gen := o.core.gen
			startedAt := o.core.startedAt
			o.mu.Unlock()

			keepRunning, recErr := o.recoverCore(runCtx, gen, startedAt, eventCoreExited, maxAttempts)
			if !keepRunning {
				return recErr
			}
		}
	}
}

func (o *Orchestrator) applyBootDelays(ctx context.Context) error {
	// Wait for WAN first, then apply optional boot stabilization delay (matching justclash.sh).
	if o.opts.WaitWANMax > 0 {
		o.log.Infof("Waiting up to %s for WAN default route", o.opts.WaitWANMax)
		if err := WaitForWAN(ctx, o.opts.WaitWANMax); err != nil {
			return err
		}
	}
	if o.opts.BootDelay > 0 {
		o.log.Infof("Applying delayed boot: sleeping %s", o.opts.BootDelay)
		timer := time.NewTimer(o.opts.BootDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return nil
}

func (o *Orchestrator) shutdown(ctx context.Context) {
	o.mu.Lock()
	o.stopControllerWatcherLocked()
	o.stopLinkWatcherLocked()
	o.network.StopWatcher()
	o.stopCoreLocked(ctx)
	o.mu.Unlock()

	o.cleanupRuntime(ctx)
}

// Stop requests a graceful stop from a running orchestrator via control.sock,
// falling back to direct cleanup if the control socket is unavailable.
func Stop(ctx context.Context, opts Options) error {
	o := New(opts)
	if err := SendControl(ctx, o.opts.ControlSocketPath, "stop"); err == nil {
		deadline := time.Now().Add(policy.StopWaitTimeout)
		for time.Now().Before(deadline) {
			if _, statErr := os.Stat(o.opts.ControlSocketPath); errors.Is(statErr, os.ErrNotExist) {
				return nil
			}
			timer := time.NewTimer(150 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
		return fmt.Errorf("timed out waiting for " + constants.DisplayName + " to stop")
	}

	o.log.Warn("Control socket unavailable; running fallback cleanup")
	_, _ = process.StopMatching(ctx, process.Query{
		Exe:         o.opts.CorePath,
		ExcludeSelf: true,
	}, policy.CoreStopGrace)
	o.cleanupRuntime(ctx)
	return nil
}

func (o *Orchestrator) cleanupRuntime(ctx context.Context) {
	// Shutdown cleanup is best effort. Cleanup logs each failure, and
	// socket cleanup still runs. If callers need a strict result, return the
	// combined errors after all cleanup steps have been attempted.
	_ = o.network.Cleanup(ctx)
	_ = os.Remove(o.opts.CoreUnixSocketPath)
	_ = os.Remove(o.opts.ControlSocketPath)
}
