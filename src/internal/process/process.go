package process

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// DefaultStopGrace is the default delay between graceful termination and forced kill.
const DefaultStopGrace = 5 * time.Second

// Info describes a discovered OS process.
type Info struct {
	PID   int
	Name  string
	Exe   string
	Args  []string
	State byte
}

// Query specifies matching criteria for locating processes.
// All non-empty fields must match.
type Query struct {
	Name            string
	Exe             string
	CmdlineContains string
	ExcludeSelf     bool
}

// StartSpec configures launching a child process.
type StartSpec struct {
	Path     string
	Args     []string
	Dir      string
	Env      []string
	UnsetEnv []string
	Stdout   io.Writer
	Stderr   io.Writer
}

// Running represents a started child process managed by this package.
type Running struct {
	cmd     *exec.Cmd
	done    chan struct{}
	waitErr error
}

// Start launches a process asynchronously and begins reaping it in the background.
func Start(ctx context.Context, spec StartSpec) (*Running, error) {
	if spec.Path == "" {
		return nil, errors.New("start process: executable path is required")
	}

	cmd := exec.CommandContext(ctx, spec.Path, spec.Args...)
	cmd.Dir = spec.Dir
	cmd.Stdout = spec.Stdout
	cmd.Stderr = spec.Stderr
	if len(spec.Env) > 0 || len(spec.UnsetEnv) > 0 {
		cmd.Env = mergeEnv(os.Environ(), spec.UnsetEnv, spec.Env)
	}
	configureCommand(cmd)

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start process %q: %w", spec.Path, err)
	}

	r := &Running{
		cmd:  cmd,
		done: make(chan struct{}),
	}
	go func() {
		r.waitErr = cmd.Wait()
		close(r.done)
	}()

	return r, nil
}

func mergeEnv(base, unset, extra []string) []string {
	if len(unset) == 0 {
		return append(base, extra...)
	}
	drop := make(map[string]struct{}, len(unset))
	for _, key := range unset {
		drop[key] = struct{}{}
	}
	out := make([]string, 0, len(base)+len(extra))
	for _, entry := range base {
		key, _, hasEq := strings.Cut(entry, "=")
		if hasEq {
			if _, skip := drop[key]; skip {
				continue
			}
		}
		out = append(out, entry)
	}
	return append(out, extra...)
}

// PID returns the child process identifier.
func (r *Running) PID() int {
	if r == nil || r.cmd == nil || r.cmd.Process == nil {
		return 0
	}
	return r.cmd.Process.Pid
}

// Done is closed once the process has exited and been waited on.
func (r *Running) Done() <-chan struct{} {
	return r.done
}

// Wait blocks until the process exits and returns its exit error, if any.
func (r *Running) Wait() error {
	<-r.done
	return r.waitErr
}

// Stop terminates the process gracefully and escalates to a forced kill after grace.
// Returning nil means the process is no longer running.
// Negative grace selects DefaultStopGrace. Zero requests an immediate kill.
func (r *Running) Stop(ctx context.Context, grace time.Duration) error {
	if grace < 0 {
		grace = DefaultStopGrace
	}
	if r == nil {
		return nil
	}

	select {
	case <-r.done:
		return nil
	default:
	}

	pid := r.PID()
	if pid > 0 && grace > 0 {
		if err := sendGracefulStop(r.cmd.Process); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return fmt.Errorf("terminate pid %d: %w", pid, err)
		}

		timer := time.NewTimer(grace)
		defer timer.Stop()

		select {
		case <-r.done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}

	if err := r.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return fmt.Errorf("kill pid %d: %w", pid, err)
	}

	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// FindIn scans a procfs-style directory (such as /proc) and returns matching processes.
func FindIn(procRoot string, q Query) ([]Info, error) {
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return nil, fmt.Errorf("read proc dir %q: %w", procRoot, err)
	}

	selfPID := os.Getpid()
	var result []Info

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 || (q.ExcludeSelf && pid == selfPID) {
			continue
		}

		if info, ok := readProcEntry(procRoot, pid, q); ok {
			result = append(result, info)
		}
	}

	return result, nil
}

// IsRunning reports whether at least one process matches q.
func IsRunning(q Query) (bool, error) {
	matches, err := Find(q)
	if err != nil {
		return false, err
	}
	return len(matches) > 0, nil
}

// StopMatching finds processes matching q (always excluding the current process),
// sends graceful termination, and escalates to a forced kill after grace.
// Negative grace selects DefaultStopGrace. Zero requests an immediate kill.
func StopMatching(ctx context.Context, q Query, grace time.Duration) ([]int, error) {
	if grace < 0 {
		grace = DefaultStopGrace
	}
	q.ExcludeSelf = true
	matches, err := Find(q)
	if err != nil {
		return nil, err
	}
	if len(matches) == 0 {
		return nil, nil
	}

	pids := make([]int, 0, len(matches))
	remaining := make(map[int]struct{}, len(matches))
	for _, m := range matches {
		pids = append(pids, m.PID)
		remaining[m.PID] = struct{}{}
	}

	var errs []error
	if grace > 0 {
		for pid := range remaining {
			if err := terminatePID(pid); err != nil && !errors.Is(err, os.ErrProcessDone) {
				errs = append(errs, fmt.Errorf("terminate pid %d: %w", pid, err))
			}
		}

		deadline := time.NewTimer(grace)
		defer deadline.Stop()
		ticker := time.NewTicker(50 * time.Millisecond)
		defer ticker.Stop()

		for len(remaining) > 0 {
			pruneExited(remaining)
			if len(remaining) == 0 {
				return pids, errors.Join(errs...)
			}
			select {
			case <-ctx.Done():
				errs = append(errs, ctx.Err())
				return pids, errors.Join(errs...)
			case <-deadline.C:
				goto forceKill
			case <-ticker.C:
			}
		}
	}

forceKill:
	for pid := range remaining {
		if err := killPID(pid); err != nil && !errors.Is(err, os.ErrProcessDone) {
			errs = append(errs, fmt.Errorf("kill pid %d: %w", pid, err))
		}
	}
	return pids, errors.Join(errs...)
}

func pruneExited(remaining map[int]struct{}) {
	for pid := range remaining {
		if !isPIDAlive(pid) {
			delete(remaining, pid)
		}
	}
}

func readProcEntry(procRoot string, pid int, q Query) (Info, bool) {
	pidDir := filepath.Join(procRoot, strconv.Itoa(pid))
	info := Info{PID: pid}

	if exe, err := os.Readlink(filepath.Join(pidDir, "exe")); err == nil {
		info.Exe = cleanExePath(exe)
	}
	if q.Exe != "" && info.Exe != q.Exe {
		return Info{}, false
	}
	if raw, err := os.ReadFile(filepath.Join(pidDir, "stat")); err == nil {
		info.State = parseProcStatState(raw)
		if info.State == 'Z' {
			return Info{}, false
		}
	}
	if raw, err := os.ReadFile(filepath.Join(pidDir, "comm")); err == nil {
		info.Name = strings.TrimSpace(string(raw))
	}
	if raw, err := os.ReadFile(filepath.Join(pidDir, "cmdline")); err == nil {
		info.Args = parseCmdline(raw)
	}
	if q.Name != "" {
		matched := info.Name == q.Name
		if !matched && info.Exe != "" && filepath.Base(info.Exe) == q.Name {
			matched = true
		}
		if !matched && len(info.Args) > 0 && filepath.Base(info.Args[0]) == q.Name {
			matched = true
		}
		if !matched {
			return Info{}, false
		}
	}
	if q.CmdlineContains != "" {
		cmdline := strings.Join(info.Args, " ")
		if !strings.Contains(cmdline, q.CmdlineContains) {
			return Info{}, false
		}
	}
	return info, true
}

func parseCmdline(raw []byte) []string {
	raw = bytes.TrimRight(raw, "\x00")
	if len(raw) == 0 {
		return nil
	}
	parts := bytes.Split(raw, []byte{0})
	args := make([]string, 0, len(parts))
	for _, p := range parts {
		if len(p) == 0 {
			continue
		}
		args = append(args, string(p))
	}
	return args
}

func parseProcStatState(raw []byte) byte {
	idx := bytes.LastIndexByte(raw, ')')
	if idx == -1 || idx+2 >= len(raw) {
		return 0
	}
	return raw[idx+2]
}

func cleanExePath(exe string) string {
	return strings.TrimSuffix(exe, " (deleted)")
}
