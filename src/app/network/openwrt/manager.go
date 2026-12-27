package openwrt

import (
	"context"
	"sync/atomic"

	rulesets "github.com/SaltyMonkey/justclash-go/src/app/network/rulesets"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

// Manager applies and removes OpenWrt network settings.
type Manager struct {
	log            *logging.Logger
	rulesetWatcher *rulesets.Watcher
	watcherCancel  context.CancelFunc
	target         atomic.Pointer[rulesetTarget]
}

type rulesetTarget struct {
	table string
	ipv6  bool
}

func New(log *logging.Logger) *Manager {
	return &Manager{log: log}
}
