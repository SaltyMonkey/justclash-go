package orchestrator

import "testing"

func TestCoreRestartAttempts(t *testing.T) {
	var opts Options
	if got := opts.coreRestartAttempts(); got != 1 {
		t.Fatalf("foreground attempts = %d, want 1", got)
	}
	opts.Procd = true
	const wantAttempts = 1 + 3 // Initial start plus three automatic restarts.
	if got := opts.coreRestartAttempts(); got != wantAttempts {
		t.Fatalf("procd attempts = %d, want %d", got, wantAttempts)
	}
}
