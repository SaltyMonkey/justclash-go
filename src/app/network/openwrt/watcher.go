package openwrt

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	nftables "github.com/SaltyMonkey/justclash-go/src/app/network/openwrt/nftables"
	rulesets "github.com/SaltyMonkey/justclash-go/src/app/network/rulesets"
)

const rulesetFreeMemThresholdBytes = 64 * 1024

func (m *Manager) createRulesetWatcher(wCtx context.Context, workdir string, refs []rulesets.Ref) (rulesetWatcherHandle, error) {
	if m.watcherFactory != nil {
		return m.watcherFactory(wCtx, workdir, refs)
	}
	return m.newRulesetWatcher(wCtx, workdir, refs)
}

func (m *Manager) newRulesetWatcher(wCtx context.Context, workdir string, refs []rulesets.Ref) (rulesetWatcherHandle, error) {
	rw, err := rulesets.NewWatcher(workdir, func(ref rulesets.Ref, filePath string) {
		var freeSize int64
		if info, statErr := os.Stat(filePath); statErr == nil && info.Size() >= rulesetFreeMemThresholdBytes {
			freeSize = info.Size()
			defer func() {
				debug.FreeOSMemory()
				m.log.Debugf("Released OS memory after updating %s (%d bytes)", filepath.Base(filePath), freeSize)
			}()
		}
		target := m.target.Load()
		if target == nil {
			return
		}
		m.updateRuleset(wCtx, target.table, ref, filePath, target.ipv6)
	})
	if err != nil {
		return nil, err
	}
	if err := rw.SetRefs(refs); err != nil {
		_ = rw.Close()
		return nil, err
	}
	return rw, nil
}

func (m *Manager) reconcileWatcher(ctx context.Context, nft *nftables.Config) error {
	if !nft.ApplyChanges || len(nft.Rulesets) == 0 {
		m.StopWatcher()
		return nil
	}
	m.target.Store(&rulesetTarget{table: nft.TableName, ipv6: nft.IPv6Enabled})

	refs := slices.Clone(nft.Rulesets)

	m.watcherMu.Lock()
	if m.watcherCancel != nil && m.watcherWorkdir != nft.RulesWorkdirPath {
		m.stopWatcherLocked()
	}
	if m.watcherCancel == nil {
		wCtx, cancel := context.WithCancel(ctx)
		rw, err := m.createRulesetWatcher(wCtx, nft.RulesWorkdirPath, refs)
		if err != nil {
			cancel()
			m.watcherMu.Unlock()
			return err
		}
		m.rulesetWatcher = rw
		m.watcherCancel = cancel
		m.watcherWorkdir = nft.RulesWorkdirPath
		m.watcherRefs = refs
		m.watcherMu.Unlock()

		go m.runRulesetWatcherLoop(wCtx, rw)
		m.log.Infof("Watching IP-CIDR ruleset(s) for updates: %s", formatRulesetNames(refs))
		return nil
	}

	if m.rulesetWatcher != nil {
		if err := m.rulesetWatcher.SetRefs(refs); err != nil {
			m.watcherMu.Unlock()
			return err
		}
	}
	m.watcherRefs = refs
	m.watcherMu.Unlock()

	m.log.Infof("Updated ruleset watcher: %s", formatRulesetNames(refs))
	return nil
}

func (m *Manager) runRulesetWatcherLoop(wCtx context.Context, rw rulesetWatcherHandle) {
	backoffs := m.watcherBackoffs
	if len(backoffs) == 0 {
		backoffs = policy.RulesetWatcherRetryBackoffs()
	}
	attempt := 0

	for {
		startedAt := time.Now()
		err := rw.Run(wCtx)
		if wCtx.Err() != nil {
			return
		}
		if time.Since(startedAt) >= policy.CoreHealthyThreshold {
			attempt = 0
		}

		m.watcherMu.Lock()
		if m.rulesetWatcher == rw {
			m.rulesetWatcher = nil
		}
		m.watcherMu.Unlock()
		_ = rw.Close()

		delay := backoffs[min(attempt, len(backoffs)-1)]
		if err != nil && !errors.Is(err, context.Canceled) {
			m.log.Warnf("Ruleset watcher stopped (%v); restarting in %s", err, delay)
		} else {
			m.log.Warnf("Ruleset watcher stopped unexpectedly; restarting in %s", delay)
		}

		nextRW := m.restartRulesetWatcher(wCtx, backoffs, &attempt)
		if nextRW == nil {
			return
		}
		rw = nextRW
	}
}

func (m *Manager) restartRulesetWatcher(wCtx context.Context, backoffs []time.Duration, attempt *int) rulesetWatcherHandle {
	for {
		delay := backoffs[min(*attempt, len(backoffs)-1)]
		if !sleepCtx(wCtx, delay) {
			return nil
		}

		m.watcherMu.Lock()
		if wCtx.Err() != nil || m.watcherCancel == nil {
			m.watcherMu.Unlock()
			return nil
		}
		workdir := m.watcherWorkdir
		refs := slices.Clone(m.watcherRefs)
		if len(refs) == 0 {
			m.stopWatcherLocked()
			m.watcherMu.Unlock()
			return nil
		}
		m.watcherMu.Unlock()

		nextRW, createErr := m.createRulesetWatcher(wCtx, workdir, refs)
		if createErr != nil {
			*attempt++
			m.log.Errorf("Failed to restart ruleset watcher: %v; retrying in %s", createErr, backoffs[min(*attempt, len(backoffs)-1)])
			continue
		}

		m.watcherMu.Lock()
		if wCtx.Err() != nil || m.watcherCancel == nil || m.watcherWorkdir != workdir {
			m.watcherMu.Unlock()
			_ = nextRW.Close()
			return nil
		}
		if !slices.Equal(refs, m.watcherRefs) {
			refs = slices.Clone(m.watcherRefs)
			if err := nextRW.SetRefs(refs); err != nil {
				m.watcherMu.Unlock()
				_ = nextRW.Close()
				*attempt++
				m.log.Errorf("Failed to apply updated rulesets to restarted watcher: %v; retrying in %s", err, backoffs[min(*attempt, len(backoffs)-1)])
				continue
			}
		}
		m.rulesetWatcher = nextRW
		target := m.target.Load()
		m.watcherMu.Unlock()

		m.log.Infof("Restarted ruleset watcher: %s", formatRulesetNames(refs))
		if target != nil && len(refs) > 0 {
			syncFn := m.watcherSync
			if syncFn == nil {
				syncFn = m.syncChangedRulesets
			}
			syncFn(wCtx, &nftables.Config{
				TableName:        target.table,
				IPv6Enabled:      target.ipv6,
				RulesWorkdirPath: workdir,
				Rulesets:         refs,
			}, nil)
		}
		*attempt++
		return nextRW
	}
}

func sleepCtx(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func formatRulesetNames(refs []rulesets.Ref) string {
	names := make([]string, 0, len(refs))
	for _, ref := range refs {
		names = append(names, ref.Name)
	}
	slices.Sort(names)
	return strings.Join(names, ", ")
}

// StopWatcher cancels file updates before bypass or core shutdown.
func (m *Manager) StopWatcher() {
	m.watcherMu.Lock()
	defer m.watcherMu.Unlock()
	m.stopWatcherLocked()
}

func (m *Manager) stopWatcherLocked() {
	if m.watcherCancel != nil {
		m.watcherCancel()
		m.watcherCancel = nil
	}
	if m.rulesetWatcher != nil {
		_ = m.rulesetWatcher.Close()
		m.rulesetWatcher = nil
		m.log.Info("Stopped ruleset watcher")
	}
	m.watcherWorkdir = ""
	m.watcherRefs = nil
}
