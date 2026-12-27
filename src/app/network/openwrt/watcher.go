package openwrt

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"

	nftables "github.com/SaltyMonkey/justclash-go/src/app/network/openwrt/nftables"
	rulesets "github.com/SaltyMonkey/justclash-go/src/app/network/rulesets"
)

const rulesetFreeMemThresholdBytes = 64 * 1024

func (m *Manager) reconcileWatcher(ctx context.Context, nft *nftables.Config) error {
	if !nft.ApplyChanges || len(nft.Rulesets) == 0 {
		m.StopWatcher()
		return nil
	}
	m.target.Store(&rulesetTarget{table: nft.TableName, ipv6: nft.IPv6Enabled})
	if m.rulesetWatcher == nil {
		wCtx, cancel := context.WithCancel(ctx)
		rw, err := rulesets.NewWatcher(nft.RulesWorkdirPath, func(ref rulesets.Ref, filePath string) {
			var freeSize int64
			if info, statErr := os.Stat(filePath); statErr == nil && info.Size() >= rulesetFreeMemThresholdBytes {
				freeSize = info.Size()
				defer func() {
					debug.FreeOSMemory()
					m.log.Debugf("Released OS memory after updating %s (%d bytes)", filepath.Base(filePath), freeSize)
				}()
			}
			target := m.target.Load()
			m.updateRuleset(wCtx, target.table, ref, filePath, target.ipv6)
		})
		if err != nil {
			cancel()
			return err
		}
		if err := rw.SetRefs(nft.Rulesets); err != nil {
			cancel()
			_ = rw.Close()
			return err
		}
		m.rulesetWatcher = rw
		m.watcherCancel = cancel
		go func() {
			if err := rw.Run(wCtx); err != nil && !errors.Is(err, context.Canceled) {
				m.log.Errorf("Ruleset watcher stopped: %v", err)
			}
		}()
		m.log.Infof("Watching IP-CIDR ruleset(s) for updates: %s", formatRulesetNames(nft.Rulesets))
		return nil
	}
	if err := m.rulesetWatcher.SetRefs(nft.Rulesets); err != nil {
		return err
	}
	m.log.Infof("Updated ruleset watcher: %s", formatRulesetNames(nft.Rulesets))
	return nil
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
	if m.watcherCancel != nil {
		m.watcherCancel()
		m.watcherCancel = nil
	}
	if m.rulesetWatcher != nil {
		_ = m.rulesetWatcher.Close()
		m.rulesetWatcher = nil
		m.log.Info("Stopped ruleset watcher")
	}
}
