package preflight

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	constants "github.com/SaltyMonkey/justclash-go/src/app/constants"
	process "github.com/SaltyMonkey/justclash-go/src/internal/process"
	procnet "github.com/SaltyMonkey/justclash-go/src/internal/procnet"
)

// CheckPortCollisions verifies that all non-zero ports are unique.
func CheckPortCollisions(ports ...int) error {
	seen := make(map[int]struct{}, len(ports))
	for _, p := range ports {
		if p == 0 {
			continue
		}
		if _, dup := seen[p]; dup {
			return fmt.Errorf("port collision detected: port %d is configured multiple times", p)
		}
		seen[p] = struct{}{}
	}
	return nil
}

// CheckPortsOccupancy verifies that none of ports are currently bound by listening TCP/UDP sockets
// according to /proc/net/{tcp,tcp6,udp,udp6}. It checks once immediately and retries once per entry
// in retryDelays (an empty slice performs a single check with no retries).
func CheckPortsOccupancy(
	ctx context.Context,
	ports []int,
	retryDelays []time.Duration,
	warnf func(format string, args ...any),
) error {
	return checkPortsOccupancyIn(ctx, "/proc/net", ports, retryDelays, warnf)
}

func checkPortsOccupancyIn(
	ctx context.Context,
	procNetDir string,
	ports []int,
	retryDelays []time.Duration,
	warnf func(format string, args ...any),
) error {
	var active []int
	for _, p := range ports {
		if p > 0 {
			active = append(active, p)
		}
	}
	if len(active) == 0 {
		return nil
	}

	var busyPort int
	for attempt := 0; ; attempt++ {
		listening, err := ListeningPortsIn(procNetDir)
		if err != nil {
			return err
		}
		busyPort = 0
		for _, p := range active {
			if _, busy := listening[p]; busy {
				busyPort = p
				break
			}
		}
		if busyPort == 0 {
			return nil
		}
		if attempt >= len(retryDelays) {
			break
		}
		delay := retryDelays[attempt]
		if delay <= 0 {
			continue
		}
		if warnf != nil {
			warnf("port %d is busy; retrying in %s", busyPort, delay)
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return fmt.Errorf("port %d is already in use by another service", busyPort)
}

// ListeningPortsIn parses Linux procNetDir/{tcp,tcp6,udp,udp6} and returns bound listening ports.
func ListeningPortsIn(procNetDir string) (map[int]struct{}, error) {
	return procnet.ListeningPorts(procNetDir)
}

// CheckAlreadyRunning detects another running JustClash orchestrator or Mihomo core process.
func CheckAlreadyRunning(corePath string, selfPID int) (bool, string, error) {
	if selfPID <= 0 {
		selfPID = os.Getpid()
	}
	procs, err := process.Find(process.Query{
		Name:        constants.ProgName,
		ExcludeSelf: true,
	})
	if err != nil {
		return false, "", err
	}
	for _, p := range procs {
		if p.PID == selfPID {
			continue
		}
		for _, arg := range p.Args {
			if arg == "start" || arg == "run" {
				return true, fmt.Sprintf("another instance of %s is already running (PID %d)", constants.ProgName, p.PID), nil
			}
		}
	}

	coreName := filepath.Base(corePath)
	coreProcs, err := process.Find(process.Query{
		Name:        coreName,
		ExcludeSelf: true,
	})
	if err != nil {
		return false, "", err
	}
	if len(coreProcs) > 0 {
		return true, fmt.Sprintf("%s core (%s) is already running (PID %d)", constants.ProgName, coreName, coreProcs[0].PID), nil
	}
	return false, "", nil
}

// CheckRequirements verifies the core binary is executable and every required external command is in PATH.
func CheckRequirements(corePath string, requiredTools ...string) error {
	var errs []error
	info, err := os.Stat(corePath)
	switch {
	case err != nil:
		errs = append(errs, fmt.Errorf("requirement missing: mihomo binary not found at %q: %w", corePath, err))
	case info.IsDir() || info.Mode()&0o111 == 0:
		errs = append(errs, fmt.Errorf("requirement missing: mihomo binary %q is not executable", corePath))
	}

	for _, tool := range requiredTools {
		if tool == "" {
			continue
		}
		if _, err := exec.LookPath(tool); err != nil {
			errs = append(errs, fmt.Errorf("requirement missing: command %q not found in PATH", tool))
		}
	}
	return errors.Join(errs...)
}

// CheckConflicts inspects resolv.conf and known DPI/proxy init scripts and returns non-fatal warnings.
func CheckConflicts(resolvConfPath string, servicePaths ...string) []string {
	var warnings []string
	external, err := hasExternalNameserver(resolvConfPath)
	if err != nil {
		warnings = append(warnings, fmt.Sprintf("cannot check nameservers in %s: %v", resolvConfPath, err))
	} else if external {
		warnings = append(warnings, fmt.Sprintf("external DNS servers listed in %s may bypass proxy rules", resolvConfPath))
	}

	var detected []string
	for _, svcPath := range servicePaths {
		if info, err := os.Stat(svcPath); err == nil && !info.IsDir() {
			detected = append(detected, filepath.Base(svcPath))
		}
	}
	if len(detected) > 0 {
		warnings = append(warnings, "potential conflict: DPI or proxy services detected ("+strings.Join(detected, ", ")+")")
	}
	return warnings
}

func hasExternalNameserver(path string) (bool, error) {
	if path == "" {
		return false, nil
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "nameserver" {
			continue
		}
		switch fields[1] {
		case "127.0.0.1", "0.0.0.0", "::1", "::":
		default:
			return true, nil
		}
	}
	return false, scanner.Err()
}
