package openwrt

import (
	"context"
	"slices"

	nftables "github.com/SaltyMonkey/justclash-go/src/app/network/openwrt/nftables"
	workdir "github.com/SaltyMonkey/justclash-go/src/app/workdir"
)

// applyFirewall reports whether the entire table was applied. Updating only
// the static sets leaves the file-backed rulesets intact.
func (m *Manager) applyFirewall(ctx context.Context, prevState *workdir.State, nft *nftables.Config, hash string, force bool) (bool, error) {
	canReuse := !force && prevState != nil && prevState.Layers.Firewall == hash
	if !nft.ApplyChanges {
		if !canReuse {
			if err := nftables.Remove(ctx, nft.TableName); err != nil {
				return false, err
			}
			m.log.Infof("Firewall rules disabled; removed table inet %s (if present)", nft.TableName)
		}
		return false, nil
	}

	// A full replace already handles a missing table.
	if canReuse {
		var err error
		canReuse, err = nftables.TableExists(ctx, nft.TableName)
		if err != nil {
			return false, err
		}
	}
	if canReuse {
		if slices.Equal(prevState.StaticIPs, nft.StaticIPs) && slices.Equal(prevState.StaticSourceIPs, nft.StaticSourceIPs) {
			return false, nil
		}
		if err := nftables.UpdateStaticSets(ctx, nft.TableName, nft.StaticIPs, nft.StaticSourceIPs, nft.IPv6Enabled); err != nil {
			return false, err
		}
		m.log.Info("Updated nftables static IP sets in place")
		return false, nil
	}

	warns, err := nftables.Apply(ctx, *nft)
	if err != nil {
		return false, err
	}
	for _, w := range warns {
		m.log.Warn(w)
	}
	m.log.Info("Applied nftables rules")
	return true, nil
}
