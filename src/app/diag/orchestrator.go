package diag

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	core "github.com/SaltyMonkey/justclash-go/src/app/core"
	orchestrator "github.com/SaltyMonkey/justclash-go/src/app/orchestrator"
	workdir "github.com/SaltyMonkey/justclash-go/src/app/workdir"
	process "github.com/SaltyMonkey/justclash-go/src/internal/process"
	unixhttp "github.com/SaltyMonkey/justclash-go/src/internal/unixhttp"
)

// OrchestratorOptions configures runtime paths inspected by InspectOrchestrator.
type OrchestratorOptions struct {
	ProgPath           string
	CorePath           string
	ControlSocketPath  string
	CoreUnixSocketPath string
	OutputConfigPath   string
	StatePath          string
	TableName          string
	FindProcs          func(process.Query) ([]process.Info, error)
	TableExists        func(string) (bool, error)
}

func fillOrchestratorDefaults(opts OrchestratorOptions) OrchestratorOptions {
	opts.ProgPath = cmp.Or(opts.ProgPath, paths.ProgPath)
	opts.CorePath = cmp.Or(opts.CorePath, paths.CorePath)
	opts.ControlSocketPath = cmp.Or(opts.ControlSocketPath, paths.ControlSocketPath)
	opts.CoreUnixSocketPath = cmp.Or(opts.CoreUnixSocketPath, paths.CoreUnixSocketPath)
	opts.OutputConfigPath = cmp.Or(opts.OutputConfigPath, paths.OutputConfigPath)
	opts.StatePath = cmp.Or(opts.StatePath, paths.StatePath)
	opts.TableName = cmp.Or(opts.TableName, defaultTableName)
	if opts.FindProcs == nil {
		opts.FindProcs = process.Find
	}
	return opts
}

// InspectOrchestrator reports live orchestrator, Mihomo, socket, config, state, and nftables status.
func InspectOrchestrator(ctx context.Context, opts OrchestratorOptions) (string, error) {
	out, _, _ := inspectOrchestratorWithPIDs(ctx, fillOrchestratorDefaults(opts))
	return out, nil
}

func inspectOrchestratorWithPIDs(ctx context.Context, opts OrchestratorOptions) (string, []int, []int) {
	orchProcs, orchErr := opts.FindProcs(process.Query{Exe: opts.ProgPath, ExcludeSelf: true})
	var orchPIDs []int
	if orchErr == nil {
		for _, p := range orchProcs {
			if len(p.Args) >= 2 && (p.Args[1] == "start" || p.Args[1] == "run") {
				orchPIDs = append(orchPIDs, p.PID)
			}
		}
	}

	coreProcs, coreErr := opts.FindProcs(process.Query{Exe: opts.CorePath, ExcludeSelf: true})
	var corePIDs []int
	if coreErr == nil {
		for _, p := range coreProcs {
			corePIDs = append(corePIDs, p.PID)
		}
	}

	var b strings.Builder
	b.WriteString("Orchestrator:\n")
	fmt.Fprintf(&b, "  running:        %s\n", formatProcessStatus(orchPIDs, orchErr))
	ctrlLabel, ctrlStatus := probeControlSocket(ctx, opts.ControlSocketPath)
	fmt.Fprintf(&b, "  control socket: %s (%s)\n", opts.ControlSocketPath, ctrlLabel)
	if ctrlStatus != nil {
		if ctrlStatus.State != "" {
			fmt.Fprintf(&b, "  state:          %s\n", ctrlStatus.State)
		}
		if ctrlStatus.Bypassed {
			b.WriteString("  bypassed:       yes\n")
		}
		fmt.Fprintf(&b, "  uptime:         %s\n", formatDuration(time.Duration(ctrlStatus.UptimeSeconds)*time.Second))
		fmt.Fprintf(&b, "  restarts:       %d\n", ctrlStatus.Restarts)
		if !ctrlStatus.LastReloadAt.IsZero() {
			if ctrlStatus.LastReloadError != "" {
				fmt.Fprintf(&b, "  last reload:    %s (error: %s)\n", ctrlStatus.LastReloadAt.Local().Format(time.DateTime), ctrlStatus.LastReloadError)
			} else {
				fmt.Fprintf(&b, "  last reload:    %s (ok)\n", ctrlStatus.LastReloadAt.Local().Format(time.DateTime))
			}
		}
		if len(ctrlStatus.ActiveRulesets) > 0 {
			fmt.Fprintf(&b, "  rulesets:       %s\n", strings.Join(ctrlStatus.ActiveRulesets, ", "))
		}
	}

	b.WriteString("\nMihomo:\n")
	fmt.Fprintf(&b, "  running:        %s\n", formatProcessStatus(corePIDs, coreErr))
	fmt.Fprintf(&b, "  unix socket:    %s (%s)\n", opts.CoreUnixSocketPath, probeMihomoSocket(ctx, opts.CoreUnixSocketPath))

	b.WriteString("\nRuntime:\n")
	fmt.Fprintf(&b, "  config:         %s (%s)\n", opts.OutputConfigPath, inspectRegularFile(opts.OutputConfigPath))
	if st, err := workdir.LoadState(opts.StatePath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(&b, "  state:          %s (absent)\n", opts.StatePath)
		} else {
			fmt.Fprintf(&b, "  state:          %s (error: %v)\n", opts.StatePath, err)
		}
	} else {
		fmt.Fprintf(&b, "  state:          %s (present, fingerprint=%s)\n", opts.StatePath, shortHash(st.ConfigFingerprint))
		writeNetworkHashes(&b, st.Layers)
		fmt.Fprintf(&b, "    core_process: %s\n", shortHash(st.Layers.CoreProcess))
	}

	writeFirewallStatus(ctx, &b, opts)

	return b.String(), orchPIDs, corePIDs
}

func formatProcessStatus(pids []int, err error) string {
	if err != nil {
		return fmt.Sprintf("error (%v)", err)
	}
	if len(pids) == 0 {
		return "no"
	}
	parts := make([]string, 0, len(pids))
	for _, pid := range pids {
		parts = append(parts, strconv.Itoa(pid))
	}
	return fmt.Sprintf("yes (pid %s)", strings.Join(parts, ", "))
}

func inspectSocketState(path string) (ok bool, state string) {
	if info, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, "absent"
		}
		return false, fmt.Sprintf("error: %v", err)
	} else if info.Mode()&os.ModeSocket == 0 {
		return false, "not a socket"
	}
	return true, "present"
}

func probeControlSocket(ctx context.Context, path string) (string, *orchestrator.Status) {
	ok, state := inspectSocketState(path)
	if !ok {
		return state, nil
	}
	probeCtx, cancel := context.WithTimeout(ctx, policy.SocketProbeTimeout)
	defer cancel()

	st, err := orchestrator.GetStatus(probeCtx, path)
	if err == nil {
		return "present, listening", &st
	}
	if opErr, ok := errors.AsType[*net.OpError](err); ok && opErr.Op == "dial" {
		return "present, unreachable", nil
	}
	return "present, listening", nil
}

func probeMihomoSocket(ctx context.Context, path string) string {
	ok, state := inspectSocketState(path)
	if !ok {
		return state
	}
	version, err := core.ReadRuntimeVersion(ctx, path, policy.SocketProbeTimeout)
	if err != nil {
		if statusErr, ok := errors.AsType[*unixhttp.StatusError](err); ok {
			return fmt.Sprintf("present, HTTP %d", statusErr.Code)
		}
		return "present, unreachable"
	}
	if version != "" {
		return fmt.Sprintf("present, responsive (%s)", version)
	}
	return "present, responsive"
}

func inspectRegularFile(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "absent"
		}
		return fmt.Sprintf("error: %v", err)
	}
	return fmt.Sprintf("present, %d bytes", info.Size())
}

func shortHash(h string) string {
	if len(h) > 12 {
		return h[:12] + "..."
	}
	if h == "" {
		return "-"
	}
	return h
}
