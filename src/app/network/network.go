package network

import (
	"context"

	workdir "github.com/SaltyMonkey/justclash-go/src/app/workdir"
)

// Manager owns network changes and the ruleset watcher. The caller serializes
// these operations and stops the watcher before shutting down the core.
type Manager interface {
	CompatFixes()
	Apply(ctx context.Context, prev *workdir.State, spec *Spec, layers workdir.LayerHashes, force bool) error
	StopWatcher()
	Cleanup(ctx context.Context) error
}
