package routing

import (
	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
)

// WithDefaults fills unset policy routing parameters for OpenWrt.
func (cfg Config) WithDefaults() Config {
	if cfg.RoutingMark == 0 {
		cfg.RoutingMark = defaults.NFTableFwmarkFinal
	}
	if cfg.RouteTable == 0 {
		cfg.RouteTable = defaults.NFRouteTable
	}
	if cfg.Priority == 0 {
		cfg.Priority = defaults.PBRPriority
	}
	return cfg
}
