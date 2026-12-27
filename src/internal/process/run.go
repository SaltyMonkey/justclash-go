package process

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// RunSpec configures a one-shot external command execution.
type RunSpec struct {
	Path          string
	Args          []string
	Dir           string
	Env           []string // Extra KEY=VALUE entries appended to os.Environ().
	Stdin         io.Reader
	Timeout       time.Duration
	CombineOutput bool // When true, stderr is merged into Result.Stdout.
}

// Result holds captured output and exit status from Run.
type Result struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// Run executes a command to completion with optional working directory, extra env vars, and timeout.
// On non-zero exit, Result still contains captured output and ExitCode alongside the wrapped error.
func Run(ctx context.Context, spec RunSpec) (Result, error) {
	if spec.Path == "" {
		return Result{}, errors.New("run process: executable path is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx := ctx
	var cancel context.CancelFunc
	if spec.Timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, spec.Timeout)
		defer cancel()
	}

	cmd := exec.CommandContext(runCtx, spec.Path, spec.Args...)
	cmd.Dir = spec.Dir
	cmd.Stdin = spec.Stdin
	if len(spec.Env) > 0 {
		cmd.Env = append(os.Environ(), spec.Env...)
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	if spec.CombineOutput {
		cmd.Stderr = &stdout
	} else {
		cmd.Stderr = &stderr
	}

	err := cmd.Run()
	res := Result{
		Stdout: stdout.Bytes(),
		Stderr: stderr.Bytes(),
	}
	if err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			res.ExitCode = exitErr.ExitCode()
		} else {
			res.ExitCode = -1
		}
		errOutput := strings.TrimSpace(string(res.Stderr))
		if spec.CombineOutput && errOutput == "" {
			errOutput = strings.TrimSpace(string(res.Stdout))
		}
		if errOutput != "" {
			return res, fmt.Errorf("run %s: %w: %s", spec.Path, err, errOutput)
		}
		return res, fmt.Errorf("run %s: %w", spec.Path, err)
	}
	return res, nil
}
