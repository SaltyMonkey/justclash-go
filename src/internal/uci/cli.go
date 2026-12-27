package uci

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	process "github.com/SaltyMonkey/justclash-go/src/internal/process"
)

const defaultCLITimeout = 15 * time.Second

// ErrEntryNotFound is returned by CLIRunner when a lookup (get/show) exits with code 1.
var ErrEntryNotFound = errors.New("uci entry not found")

// CLIRunner executes OpenWrt uci CLI invocations.
type CLIRunner interface {
	Run(ctx context.Context, args ...string) (string, error)
}

// ExecCLIRunner invokes the system uci binary through internal/process.
type ExecCLIRunner struct {
	Bin     string
	Timeout time.Duration
}

// NewExecCLIRunner returns an ExecCLIRunner using default binary name and timeout.
func NewExecCLIRunner() *ExecCLIRunner {
	return &ExecCLIRunner{
		Bin:     "uci",
		Timeout: defaultCLITimeout,
	}
}

// Run executes uci with args and maps exit code 1 on get/show lookups to ErrEntryNotFound.
func (r *ExecCLIRunner) Run(ctx context.Context, args ...string) (string, error) {
	bin := r.Bin
	if bin == "" {
		bin = "uci"
	}
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = defaultCLITimeout
	}
	res, err := process.Run(ctx, process.RunSpec{
		Path:    bin,
		Args:    args,
		Timeout: timeout,
	})
	if err != nil {
		if res.ExitCode == 1 && isLookupArgs(args) {
			return "", ErrEntryNotFound
		}
		return "", fmt.Errorf("uci %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSuffix(string(res.Stdout), "\n"), nil
}

func isLookupArgs(args []string) bool {
	for _, a := range args {
		if a == "get" || a == "show" {
			return true
		}
	}
	return false
}
