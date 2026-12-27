package openwrt

import (
	"context"
	"errors"
	"fmt"

	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	dnsmasq "github.com/SaltyMonkey/justclash-go/src/app/network/openwrt/dnsmasq"
	nftables "github.com/SaltyMonkey/justclash-go/src/app/network/openwrt/nftables"
	routing "github.com/SaltyMonkey/justclash-go/src/app/network/routing"
	internalnetlink "github.com/SaltyMonkey/justclash-go/src/internal/netlink"
)

// Cleanup attempts every network cleanup step and returns the combined errors.
func (m *Manager) Cleanup(ctx context.Context) error {
	var errs []error
	if err := nftables.Remove(ctx, defaults.NFTableName); err != nil {
		m.log.Warnf("Failed to remove nftables table: %v", err)
		errs = append(errs, fmt.Errorf("remove nftables table: %w", err))
	} else {
		m.log.Infof("Cleaned up nftables table inet %s", defaults.NFTableName)
	}

	if mgr, err := internalnetlink.New(); err == nil {
		if err := routing.Remove(mgr, defaults.NFTableFwmarkFinal, defaults.NFRouteTable); err != nil {
			m.log.Warnf("Failed to remove policy routing: %v", err)
			errs = append(errs, fmt.Errorf("remove policy routing: %w", err))
		} else {
			m.log.Info("Cleaned up policy routing")
		}
		mgr.Close()
	} else {
		m.log.Warnf("Failed to open netlink for cleanup: %v", err)
		errs = append(errs, fmt.Errorf("open netlink for cleanup: %w", err))
	}

	if err := dnsmasq.Restore(ctx, dnsmasq.NewExecRunner(), constants.ProgName); err != nil {
		m.log.Warnf("Failed to restore dnsmasq: %v", err)
		errs = append(errs, fmt.Errorf("restore dnsmasq: %w", err))
	} else {
		m.log.Info("Restored dnsmasq configuration")
	}
	return errors.Join(errs...)
}
