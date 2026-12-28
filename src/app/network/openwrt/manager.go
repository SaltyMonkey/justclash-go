package openwrt

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	nftables "github.com/SaltyMonkey/justclash-go/src/app/network/openwrt/nftables"
	rulesets "github.com/SaltyMonkey/justclash-go/src/app/network/rulesets"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

type rulesetWatcherHandle interface {
	SetRefs(refs []rulesets.Ref) error
	Run(ctx context.Context) error
	Close() error
}

// Manager applies and removes OpenWrt network settings.
type Manager struct {
	log             *logging.Logger
	watcherMu       sync.Mutex
	rulesetWatcher  rulesetWatcherHandle
	watcherCancel   context.CancelFunc
	watcherWorkdir  string
	watcherRefs     []rulesets.Ref
	watcherFactory  func(ctx context.Context, workdir string, refs []rulesets.Ref) (rulesetWatcherHandle, error)
	watcherBackoffs []time.Duration
	watcherSync     func(ctx context.Context, nft *nftables.Config, before map[string]rulesetFileStamp)
	target          atomic.Pointer[rulesetTarget]
}

type rulesetTarget struct {
	table string
	ipv6  bool
}

func New(log *logging.Logger) *Manager {
	return &Manager{log: log}
}
