package orchestrator

import (
	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
)

// coreRestartAttempts keeps the foreground retry budget independent of procd.
func (opts *Options) coreRestartAttempts() int {
	if opts.Procd {
		return defaults.CoreRestartRetries
	}
	return 1
}
