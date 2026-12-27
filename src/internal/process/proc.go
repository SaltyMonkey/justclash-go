package process

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
)

// Find scans /proc and returns processes matching q.
func Find(q Query) ([]Info, error) {
	return FindIn("/proc", q)
}

func configureCommand(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		return cmd.Process.Signal(syscall.SIGTERM)
	}
}

func sendGracefulStop(proc *os.Process) error {
	return proc.Signal(syscall.SIGTERM)
}

func terminatePID(pid int) error {
	return mapESRCH(syscall.Kill(pid, syscall.SIGTERM))
}

func killPID(pid int) error {
	return mapESRCH(syscall.Kill(pid, syscall.SIGKILL))
}

func isPIDAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	if errors.Is(err, syscall.ESRCH) {
		return false
	}
	if raw, readErr := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat")); readErr == nil {
		if parseProcStatState(raw) == 'Z' {
			return false
		}
	}
	return err == nil || errors.Is(err, syscall.EPERM)
}

func mapESRCH(err error) error {
	if errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	}
	return err
}
