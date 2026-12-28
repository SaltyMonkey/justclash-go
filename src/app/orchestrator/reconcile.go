package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	config "github.com/SaltyMonkey/justclash-go/src/app/config"
	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	core "github.com/SaltyMonkey/justclash-go/src/app/core"
	generator "github.com/SaltyMonkey/justclash-go/src/app/generator"
	network "github.com/SaltyMonkey/justclash-go/src/app/network"
	preflight "github.com/SaltyMonkey/justclash-go/src/app/preflight"
	resources "github.com/SaltyMonkey/justclash-go/src/app/resources"
	schedule "github.com/SaltyMonkey/justclash-go/src/app/schedule"
	workdir "github.com/SaltyMonkey/justclash-go/src/app/workdir"
	fsutil "github.com/SaltyMonkey/justclash-go/src/internal/fsutil"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

type reconcileInput struct {
	uciCfg        *uci.Config
	userRulesets  config.RulesetSnapshot
	safePaths     []string
	bindInterface string
	bindAddr      string
	validateEnv   []string
	prevState     *workdir.State
	fingerprint   string
}

func (o *Orchestrator) reloadLocked(ctx context.Context) error {
	event, err := o.reconcileLocked(ctx, false)
	event.Type = eventReloadSucceeded
	if err != nil {
		event.Type = eventReloadFailed
	}
	o.recordEvent(event)
	return err
}

// The caller publishes the measurements once the operation's outcome is known.
func (o *Orchestrator) reconcileLocked(ctx context.Context, isInitial bool) (Event, error) {
	// Return pages from temporary UCI, generator AST, and snapshot allocations after reconcile exits.
	defer debug.FreeOSMemory()
	timer := newReconcileTimer()
	err := o.applyConfigLocked(ctx, isInitial, &timer)
	event := timer.finish(err)
	if err != nil {
		o.recordReconcileStatus(isInitial, "", nil, err)
	} else {
		o.dataReloadPending = false
	}
	return event, err
}

func (o *Orchestrator) repairLocked(ctx context.Context) error {
	start := time.Now()
	err := o.repairNetworkLocked(ctx)
	o.recordResult(start, eventRepairSucceeded, eventRepairFailed, err)
	return err
}

func (o *Orchestrator) repairNetworkLocked(ctx context.Context) error {
	lock, err := resources.LockForRead(ctx, o.opts.RulesetsFile)
	if err != nil {
		return err
	}
	defer lock.Close()

	in, err := o.loadAndValidateLocked(ctx, false)
	if err != nil {
		return err
	}
	if in.prevState == nil {
		return errors.New("no active runtime state found; run '" + constants.ProgName + " reload'")
	}
	if in.prevState.ConfigFingerprint != in.fingerprint {
		return errors.New("configuration has pending changes; run '" + constants.ProgName + " reload' first")
	}
	snap, err := buildSnapshot(in.uciCfg, o.opts, in.bindAddr, in.prevState.StaticIPs, in.prevState.StaticSourceIPs, in.prevState.IPCIDRRulesets, in.safePaths)
	if err != nil {
		return err
	}
	if err := o.reconcileNetworkLocked(ctx, in.prevState, snap, true); err != nil {
		return err
	}
	o.setStatusBypassed(false)
	o.log.Info("Network layer repaired")
	return nil
}

func (o *Orchestrator) bypassOnLocked(ctx context.Context) error {
	if o.statusSnapshot().Bypassed {
		o.log.Info("Bypass mode is already active")
		return nil
	}
	o.network.StopWatcher()
	if err := o.network.Cleanup(ctx); err != nil {
		o.recordEvent(Event{Type: eventNetworkFailed, Reason: "cleanup_failed"})
		return o.invalidateAfterFailure(err)
	}
	o.setStatusBypassed(true)
	o.log.Info("Bypass mode enabled (nftables, policy routing, and dnsmasq paused)")
	return nil
}

func (o *Orchestrator) bypassOffLocked(ctx context.Context) error {
	if !o.statusSnapshot().Bypassed {
		o.log.Info("Bypass mode is already inactive")
		return nil
	}
	if err := o.repairNetworkLocked(ctx); err != nil {
		return err
	}
	o.log.Info("Bypass mode disabled (network interception restored)")
	return nil
}

func (o *Orchestrator) startDataUpdate(ctx context.Context) error {
	if o.stopRequested.Load() {
		return errControlNotReady
	}
	if !o.dataUpdateRunning.CompareAndSwap(false, true) {
		return errControlBusy
	}
	o.log.Info("Service data update requested")
	go func() {
		defer o.dataUpdateRunning.Store(false)
		defer debug.FreeOSMemory()
		o.runDataUpdate(ctx)
	}()
	return nil
}

func (o *Orchestrator) runDataUpdate(ctx context.Context) {
	startedAt := time.Now()
	updateCtx, cancel := context.WithTimeout(ctx, policy.DataUpdateTimeout)
	defer cancel()

	destByFile := map[string]string{
		paths.RulesetsFilename:       o.opts.RulesetsFile,
		paths.RulesetsBlocksFilename: o.opts.BlockRulesetsFile,
		paths.UserAgentsFilename:     o.opts.UserAgentsFile,
		paths.DoHFilename:            o.opts.DoHFile,
	}
	targets := resources.DefaultTargets()
	for i := range targets {
		if dest, ok := destByFile[targets[i].Filename]; ok && dest != "" {
			targets[i].DestPath = dest
		}
	}

	baseURL := resources.LoadBaseURL(o.opts.ConfigPath)
	update, err := resources.PrepareUpdate(updateCtx, nil, baseURL, targets)
	if err != nil {
		if !o.stopRequested.Load() {
			o.recordEvent(Event{Type: eventDataUpdateFailed, Reason: "prepare_failed", DurationMS: time.Since(startedAt).Milliseconds()})
			o.log.Errorf("Service data update failed: %v", err)
		}
		return
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	if o.stopRequested.Load() {
		update.Close()
		return
	}
	var updatedFiles []string
	changed, err := update.Commit(updateCtx, func(t resources.Target) {
		updatedFiles = append(updatedFiles, t.Filename)
		o.log.Infof("Updated %s (%s)", t.Label, t.DestPath)
	})
	update.Close()
	o.dataReloadPending = o.dataReloadPending || changed
	if err != nil {
		o.recordEvent(Event{Type: eventDataUpdateFailed, Reason: "commit_failed", DurationMS: time.Since(startedAt).Milliseconds()})
		o.log.Errorf("Service data update failed: %v", err)
		return
	}
	if changed {
		o.recordEvent(Event{
			Type:       eventDataUpdated,
			DurationMS: time.Since(startedAt).Milliseconds(),
			Resources:  updatedFiles,
		})
	}
	if err := o.reloadPendingDataLocked(ctx); err != nil {
		o.log.Errorf("Reload after service data update failed: %v", err)
	}
}

func (o *Orchestrator) reloadPendingDataLocked(ctx context.Context) error {
	if !o.dataReloadPending {
		o.log.Info("Service data is already up to date")
		return nil
	}
	st := o.statusSnapshot()
	if st.State != "running" || st.Bypassed {
		o.log.Info("Service data changed; changes will apply on the next reload")
		return nil
	}
	return o.reloadLocked(ctx)
}

func (o *Orchestrator) runBackup() error {
	if o.stopRequested.Load() {
		return errControlNotReady
	}
	if !o.backupRunning.CompareAndSwap(false, true) {
		return errControlBusy
	}
	defer o.backupRunning.Store(false)
	defer debug.FreeOSMemory()

	start := time.Now()
	err := o.createBackup()
	o.recordResult(start, eventBackupCreated, eventBackupFailed, err)
	return err
}

func (o *Orchestrator) createBackup() error {
	settings, err := schedule.LoadSettings(o.opts.ConfigPath)
	if err != nil {
		return fmt.Errorf("read backup settings: %w", err)
	}
	dir := strings.TrimSpace(settings.ConfigBackupDir)
	if dir == "" {
		dir = paths.ConfigBackupDir
	}
	if err := schedule.ValidateBackupDir(dir); err != nil {
		return fmt.Errorf("invalid backup directory: %w", err)
	}
	keep := settings.ConfigBackupKeep
	if keep < 1 {
		keep = defaults.ConfigBackupKeep
	}

	archivePath := config.DefaultBackupPathInDir(dir, constants.Version, time.Now())
	archived, err := config.Backup(archivePath, config.BackupOptions{
		ConfigPath:            o.opts.ConfigPath,
		UserRulesetsFile:      o.opts.UserRulesetsFile,
		UserBlockRulesetsFile: o.opts.UserBlockRulesetsFile,
	})
	if err != nil {
		return fmt.Errorf("create config backup: %w", err)
	}
	pruned, err := config.PruneBackups(dir, keep)
	if err != nil {
		o.log.Warnf("Config backup created (%s), but pruning old backups failed: %v", archivePath, err)
		return nil
	}
	o.log.Infof("Config backup created: %s (%d file(s), pruned %d)", archivePath, len(archived), pruned)
	return nil
}

func (o *Orchestrator) invalidateAfterFailure(cause error) error {
	if err := workdir.InvalidateState(o.opts.StatePath); err != nil {
		return errors.Join(cause, err)
	}
	return cause
}

func (o *Orchestrator) applyConfigLocked(ctx context.Context, isInitial bool, timer *reconcileTimer) error {
	lock, err := resources.LockForRead(ctx, o.opts.RulesetsFile)
	if err != nil {
		return &exitError{reason: "config_failure", err: err}
	}
	defer lock.Close()

	in, err := o.loadAndValidateLocked(ctx, isInitial)
	if err != nil {
		return err
	}

	timer.next("config_ms")
	configReused, snap, err := o.reconcileConfigLocked(ctx, in, isInitial)
	if err != nil {
		return &exitError{reason: "config_failure", err: err}
	}

	timer.configReused = configReused
	if err := o.reconcileCoreLocked(ctx, in.prevState, snap, configReused, isInitial, timer); err != nil {
		return o.invalidateAfterFailure(err)
	}
	timer.next("network_ms")
	// Bypass removes network rules even when their saved hashes still match.
	forceNetwork := isInitial || o.statusSnapshot().Bypassed
	if err := o.reconcileNetworkLocked(ctx, in.prevState, snap, forceNetwork); err != nil {
		return err
	}
	o.setStatusBypassed(false)

	timer.next("state_ms")
	staticIPs, staticSourceIPs := snap.network.StaticLists()
	newState := &workdir.State{
		ConfigFingerprint: in.fingerprint,
		Layers:            snap.layers,
		StaticIPs:         staticIPs,
		StaticSourceIPs:   staticSourceIPs,
		IPCIDRRulesets:    snap.stateRulesets,
	}
	if err := workdir.SaveState(o.opts.StatePath, newState); err != nil {
		return o.invalidateAfterFailure(err)
	}
	// Copy coreSpec so GC does not retain the full runtimeSnapshot allocation.
	coreSpec := snap.coreSpec
	o.currentCoreSpec = &coreSpec
	rulesetNames := make([]string, 0, len(snap.stateRulesets))
	for _, r := range snap.stateRulesets {
		rulesetNames = append(rulesetNames, r.Name)
	}
	slices.Sort(rulesetNames)
	o.recordReconcileStatus(isInitial, in.fingerprint, rulesetNames, nil)
	if err := o.reconcileControllerWatcherLocked(ctx, in.bindInterface, in.bindAddr); err != nil {
		o.log.Warnf("Controller IP watcher warning: %v", err)
	}
	o.reconcileLinkWatcherLocked(ctx, collectWatchedInterfaces(in.uciCfg))
	return nil
}

func (o *Orchestrator) loadAndValidateLocked(ctx context.Context, isInitial bool) (*reconcileInput, error) {
	uciCfg, err := config.LoadWithCredentials(o.opts.ConfigPath)
	if err != nil {
		return nil, &exitError{reason: "config_failure", err: err}
	}
	if valErrs := config.Validate(uciCfg); len(valErrs) > 0 {
		for _, msg := range valErrs {
			o.log.Errorf("config validation: %s", msg)
		}
		return nil, &exitError{reason: "config_failure", err: fmt.Errorf("UCI configuration validation failed (%d error(s))", len(valErrs))}
	}

	settingsSec, _ := uciCfg.Section("settings")
	proxySec, _ := uciCfg.Section("proxy")

	requiredTools, checkTProxyPort := preflight.NetworkRequirements(settingsSec, proxySec)
	if err := preflight.CheckRequirements(o.opts.CorePath, requiredTools...); err != nil {
		return nil, &exitError{reason: "preflight_failure", err: err}
	}

	dnsListenPort := proxySec.GetIntOr("dns_listen_port", defaults.DNSListenPort)
	checkPorts := []int{dnsListenPort, checkTProxyPort, defaults.ExternalControllerPort}
	for _, sec := range uciCfg.SectionsByType("inbound") {
		if !(&sec).GetBoolOr("enabled", true) || strings.TrimSpace(sec.GetOr("name", "")) == "" {
			continue
		}
		checkPorts = append(checkPorts, (&sec).GetIntOr("port", defaults.InboundPort))
	}
	if err := preflight.CheckPortCollisions(checkPorts...); err != nil {
		return nil, &exitError{reason: "preflight_failure", err: err}
	}
	if isInitial {
		if err := preflight.CheckPortsOccupancy(
			ctx,
			checkPorts,
			policy.PortOccupancyBackoffs(),
			o.log.Warnf,
		); err != nil {
			return nil, &exitError{reason: "preflight_failure", err: err}
		}
		for _, w := range preflight.CheckConflicts(o.opts.ResolvConfPath, preflight.DefaultConflictServices()...) {
			o.log.Warn(w)
		}
	}

	bindInterface := proxySec.GetTrimmedOr("controller_bind_interface", defaults.ControllerBindInterface)
	bindAddr, err := ResolveControllerBindAddr(bindInterface)
	if err != nil {
		return nil, &exitError{reason: "preflight_failure", err: err}
	}
	if err := workdir.Ensure(o.opts.WorkdirPath); err != nil {
		return nil, err
	}

	apiTLS := proxySec.GetBoolOr("api_tls", defaults.APITLS)
	apiTLSCert := proxySec.GetTrimmedOr("api_tls_cert", paths.DefaultAPITLSCertPath)
	apiTLSKey := proxySec.GetTrimmedOr("api_tls_key", paths.DefaultAPITLSKeyPath)
	persistentExtRules := settingsSec.GetBoolOr("mihomo_persistent_ext_rules", defaults.MihomoPersistentExtRules)
	userRulesets, err := config.SnapshotRulesets(o.opts.UserRulesetsFile, o.opts.UserBlockRulesetsFile)
	if err != nil {
		return nil, &exitError{reason: "config_failure", err: err}
	}
	safePaths := buildSafePaths(o.opts, apiTLS, apiTLSCert, apiTLSKey, persistentExtRules, userRulesets)
	// Keep validation environment settings in sync with the runtime
	// coreProcessSpec constructed in buildSnapshot().
	validateEnv := coreProcessSpec{
		MemLimitMiB:     settingsSec.GetIntOr("mihomo_mem_limit", defaults.MihomoMemLimit),
		GOGC:            settingsSec.GetIntOr("mihomo_gogc", defaults.MihomoGOGC),
		GOMAXPROCS:      settingsSec.GetIntOr("mihomo_gomaxprocs", defaults.MihomoGOMaxProcs),
		DisableSystemCA: settingsSec.GetBoolOr("mihomo_disable_system_ca", false),
		DisableEmbedCA:  settingsSec.GetBoolOr("mihomo_disable_embed_ca", false),
		SafePaths:       safePaths,
	}.env()

	var prevState *workdir.State
	if loaded, loadErr := workdir.LoadState(o.opts.StatePath); loadErr == nil {
		prevState = loaded
	} else if !errors.Is(loadErr, os.ErrNotExist) {
		o.log.Warnf("Ignoring unreadable state file %s: %v", o.opts.StatePath, loadErr)
	}

	configHash, err := config.FilteredUCIHash(uciCfg)
	if err != nil {
		return nil, err
	}
	fp, err := workdir.ConfigFingerprintWithDigest(
		configHash,
		bindAddr,
		userRulesets.Digest,
		o.opts.RulesetsFile,
		o.opts.UserRulesetsFile,
		o.opts.BlockRulesetsFile,
		o.opts.UserBlockRulesetsFile,
		o.opts.UserAgentsFile,
	)
	if err != nil {
		return nil, err
	}

	return &reconcileInput{
		uciCfg:        uciCfg,
		userRulesets:  userRulesets,
		safePaths:     safePaths,
		bindInterface: bindInterface,
		bindAddr:      bindAddr,
		validateEnv:   validateEnv,
		prevState:     prevState,
		fingerprint:   fp,
	}, nil
}

func (o *Orchestrator) promoteValidatedConfig(candidatePath string) error {
	// Keep the in-memory layer hashes for this reload only. A later reload must
	// never reuse the old fingerprint with the newly promoted config.
	if err := workdir.InvalidateState(o.opts.StatePath); err != nil {
		return err
	}
	if err := os.Rename(candidatePath, o.opts.OutputConfigPath); err != nil {
		return fmt.Errorf("promote validated config: %w", err)
	}
	return nil
}

func (o *Orchestrator) reconcileConfigLocked(ctx context.Context, in *reconcileInput, isInitial bool) (bool, *runtimeSnapshot, error) {
	var staticIPs, staticSrcIPs []string
	var rulesets []workdir.IPCIDRRuleset
	configReused := workdir.CanReuseConfig(in.prevState, o.opts.OutputConfigPath, in.fingerprint)
	if configReused {
		if isInitial {
			o.log.Infof("Validating cached %s", o.opts.OutputConfigPath)
			if err := core.ValidateConfig(ctx, o.opts.CorePath, o.opts.WorkdirPath, o.opts.OutputConfigPath, in.validateEnv...); err != nil {
				return false, nil, err
			}
		} else {
			o.log.Infof("Reusing up-to-date %s", o.opts.OutputConfigPath)
		}
		staticIPs = in.prevState.StaticIPs
		staticSrcIPs = in.prevState.StaticSourceIPs
		rulesets = in.prevState.IPCIDRRulesets
	} else {
		genRes, err := generator.Generate(ctx, in.uciCfg, generator.Options{
			UserRulesets:             in.userRulesets,
			ControllerBindAddr:       in.bindAddr,
			ControllerUnixSocketPath: o.opts.CoreUnixSocketPath,
			DashboardPath:            o.opts.DashboardPath,
			RulesetsFile:             o.opts.RulesetsFile,
			UserRulesetsFile:         o.opts.UserRulesetsFile,
			BlockRulesetsFile:        o.opts.BlockRulesetsFile,
			UserBlockRulesetsFile:    o.opts.UserBlockRulesetsFile,
			UserAgentsFile:           o.opts.UserAgentsFile,
			RulesWorkdirPath:         o.opts.RulesWorkdirPath,
			CoreVersionProvider: func(c context.Context) string {
				return core.ReadVersion(c, o.opts.CorePath)
			},
		})
		if err != nil {
			return false, nil, fmt.Errorf("generate mihomo config: %w", err)
		}
		for _, w := range genRes.Warnings {
			o.log.Warn(w)
		}

		// Validate candidate config before overwriting the active config.json.
		candidatePath := o.opts.OutputConfigPath + ".new"
		var size int
		if err := fsutil.WriteStreamAtomic(candidatePath, fsutil.FileModePrivate, func(w io.Writer) error {
			var writeErr error
			size, writeErr = generator.WriteConfig(w, genRes)
			return writeErr
		}); err != nil {
			return false, nil, err
		}
		if err := core.ValidateConfig(ctx, o.opts.CorePath, o.opts.WorkdirPath, candidatePath, in.validateEnv...); err != nil {
			_ = os.Remove(candidatePath)
			return false, nil, err
		}
		if err := o.promoteValidatedConfig(candidatePath); err != nil {
			_ = os.Remove(candidatePath)
			return false, nil, err
		}
		o.log.Infof("Generated %s (%d bytes)", o.opts.OutputConfigPath, size)

		staticIPs = genRes.ActiveStaticIPs
		staticSrcIPs = genRes.ActiveStaticSourceIPs
		rulesets = make([]workdir.IPCIDRRuleset, 0, len(genRes.ActiveIPCIDRRulesets))
		for _, r := range genRes.ActiveIPCIDRRulesets {
			rulesets = append(rulesets, workdir.IPCIDRRuleset{Name: r.Name, URL: r.URL})
		}
	}

	snap, err := buildSnapshot(in.uciCfg, o.opts, in.bindAddr, staticIPs, staticSrcIPs, rulesets, in.safePaths)
	if err != nil {
		return false, nil, err
	}

	if schedSettings, schedErr := schedule.SettingsFromConfig(in.uciCfg); schedErr != nil {
		o.log.Warnf("Failed to load schedule settings: %v", schedErr)
	} else if schedRes, syncErr := schedule.Sync(ctx, schedSettings); syncErr != nil {
		o.log.Warnf("Scheduled tasks update failed; continuing: %v", syncErr)
	} else if schedRes.Changed {
		o.log.Infof("Synchronized cron jobs (cron restarted=%t)", schedRes.Restarted)
	}

	if err := workdir.ApplyPersistentRules(snap.coreSpec.PersistentExtRules, o.opts.RulesWorkdirPath, o.opts.PersistentRulesPath); err != nil {
		return false, nil, err
	}
	if err := workdir.ApplyPersistentCache(snap.coreSpec.PersistentCache, o.opts.CacheDBPath, o.opts.PersistentCachePath); err != nil {
		return false, nil, err
	}

	return configReused, snap, nil
}

func (o *Orchestrator) reconcileCoreLocked(ctx context.Context, prevState *workdir.State, snap *runtimeSnapshot, configReused, isInitial bool, timer *reconcileTimer) error {
	restart := isInitial || o.core == nil || prevState == nil || prevState.Layers.CoreProcess != snap.layers.CoreProcess
	if !restart && configReused {
		return nil
	}
	timer.next("core_ms")
	if restart {
		if err := o.restartCoreLocked(ctx, snap.coreSpec); err != nil {
			return err
		}
		o.coreRestarts = 0
		return nil
	}
	if err := core.ReloadViaUnixSocket(ctx, o.opts.CoreUnixSocketPath, o.opts.OutputConfigPath); err != nil {
		o.log.Warnf("Unix socket reload failed (%v); restarting mihomo", err)
		if err := o.restartCoreLocked(ctx, snap.coreSpec); err != nil {
			return err
		}
		o.coreRestarts = 0
		return nil
	}
	o.log.Info("Mihomo configuration hot-reloaded via unix socket")
	o.coreRestarts = 0
	return nil
}

func (o *Orchestrator) reconcileNetworkLocked(ctx context.Context, prevState *workdir.State, snap *runtimeSnapshot, force bool) error {
	if err := o.applyNetworkLocked(ctx, prevState, snap, force); err != nil {
		// Earlier layers may already have changed. Let Run clean up the network
		// once we release o.mu, and force a fresh apply on the next start.
		err = o.invalidateAfterFailure(err)
		if ctx.Err() == nil {
			o.log.Error("Network apply failed, stopping service")
			o.recordEvent(Event{Type: eventNetworkFailed, Reason: "apply_failed"})
			o.requestStop(fmt.Errorf("apply network: %w", err))
		}
		return err
	}
	return nil
}

func (o *Orchestrator) applyNetworkLocked(ctx context.Context, prevState *workdir.State, snap *runtimeSnapshot, force bool) error {
	err := o.network.Apply(ctx, prevState, &snap.network, snap.layers, force)
	if err == nil {
		return nil
	}
	failure := &exitError{reason: "network_failure", err: err}
	if detail, ok := errors.AsType[*network.ApplyError](err); ok {
		failure.component = detail.Component
	}
	return failure
}
