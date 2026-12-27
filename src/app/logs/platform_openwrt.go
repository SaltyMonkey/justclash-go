package logs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"syscall"
)

// Tail returns the last limit log lines matching tag from OpenWrt logread.
func Tail(ctx context.Context, tag string, limit int) ([]string, error) {
	if limit < 0 {
		return nil, fmt.Errorf("invalid line count %d: must be non-negative", limit)
	}
	if limit == 0 {
		return nil, nil
	}

	cmd := exec.CommandContext(ctx, "logread", "-e", tag)
	cmd.Cancel = func() error {
		return cmd.Process.Signal(syscall.SIGTERM)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("open logread stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start logread: %w", err)
	}

	lines, readErr := tailLines(stdout, limit)
	waitErr := cmd.Wait()
	if readErr != nil {
		return nil, fmt.Errorf("read logread output: %w", readErr)
	}
	if waitErr != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("logread failed: %w", waitErr)
	}
	return lines, nil
}

// Follow streams matching logread entries to stdout until ctx is canceled or logread exits.
func Follow(ctx context.Context, tag string, stdout, stderr io.Writer) error {
	cmd := exec.CommandContext(ctx, "logread", "-f", "-e", tag)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Cancel = func() error {
		return cmd.Process.Signal(syscall.SIGTERM)
	}

	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return ctx.Err()
		}
		return fmt.Errorf("logread follow failed: %w", err)
	}
	return nil
}
