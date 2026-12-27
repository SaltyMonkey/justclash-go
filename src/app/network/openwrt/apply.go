package openwrt

import (
	"context"
	"fmt"

	dnsmasq "github.com/SaltyMonkey/justclash-go/src/app/network/openwrt/dnsmasq"
	routing "github.com/SaltyMonkey/justclash-go/src/app/network/routing"
	workdir "github.com/SaltyMonkey/justclash-go/src/app/workdir"
	internalnetlink "github.com/SaltyMonkey/justclash-go/src/internal/netlink"
)

// ApplyError identifies the failed layer for the orchestrator's exit report.
type ApplyError struct {
	Component string
	Err       error
}

func (e *ApplyError) Error() string { return e.Err.Error() }
func (e *ApplyError) Unwrap() error { return e.Err }

// Apply reconciles network layers in order, preserving unchanged layers on reload.
func (m *Manager) Apply(ctx context.Context, prevState *workdir.State, spec *Spec, layers workdir.LayerHashes, force bool) error {
	nft := &spec.NFTables
	if force || prevState == nil || prevState.Layers.Routing != layers.Routing {
		if err := m.applyRouting(spec.Routing); err != nil {
			return &ApplyError{Component: "routing", Err: err}
		}
	}
	var beforeStamps map[string]rulesetFileStamp
	if nft.ApplyChanges && len(nft.Rulesets) > 0 {
		beforeStamps = snapshotRulesetStamps(nft.RulesWorkdirPath, nft.Rulesets)
	}
	nftApplied, err := m.applyFirewall(ctx, prevState, nft, layers.Firewall, force)
	if err != nil {
		return &ApplyError{Component: "nftables", Err: err}
	}
	// Start/update the fsnotify watcher before the slower dnsmasq reload so files
	// downloaded by Mihomo immediately after startup are never missed.
	if err := m.reconcileWatcher(ctx, nft); err != nil {
		m.log.Warnf("Ruleset watcher warning: %v", err)
	}
	if nftApplied && len(nft.Rulesets) > 0 {
		m.syncChangedRulesets(ctx, nft, beforeStamps)
	}
	if force || prevState == nil || prevState.Layers.DNS != layers.DNS {
		if err := m.applyDNS(ctx, spec.DNSMasq); err != nil {
			return &ApplyError{Component: "dnsmasq", Err: err}
		}
	}
	return nil
}

func (m *Manager) applyRouting(cfg routing.Config) error {
	mgr, err := internalnetlink.New()
	if err != nil {
		return err
	}
	defer mgr.Close()
	if err := routing.Apply(mgr, cfg); err != nil {
		return err
	}
	m.log.Info("Policy routing updated")
	return nil
}

func (m *Manager) applyDNS(ctx context.Context, opts dnsmasq.Options) error {
	if err := dnsmasq.Update(ctx, dnsmasq.NewExecRunner(), opts); err != nil {
		return fmt.Errorf("reconcile dnsmasq: %w", err)
	}
	m.log.Info("Dnsmasq configuration reconciled")
	return nil
}
