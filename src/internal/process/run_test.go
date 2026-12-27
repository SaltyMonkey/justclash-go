package process

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestRunCapturesStdoutEnvAndExitCode(t *testing.T) {
	res, err := Run(context.Background(), RunSpec{
		Path:    "/bin/sh",
		Args:    []string{"-c", "printf '%s' \"$JC_TEST_ENV\""},
		Env:     []string{"JC_TEST_ENV=hello"},
		Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if string(res.Stdout) != "hello" || res.ExitCode != 0 {
		t.Fatalf("unexpected result: stdout=%q exit=%d", res.Stdout, res.ExitCode)
	}

	resErr, err := Run(context.Background(), RunSpec{
		Path:    "/bin/sh",
		Args:    []string{"-c", "printf 'boom' >&2; exit 7"},
		Timeout: 5 * time.Second,
	})
	if err == nil {
		t.Fatal("expected non-zero exit error")
	}
	if resErr.ExitCode != 7 || string(resErr.Stderr) != "boom" || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("unexpected error result: exit=%d stderr=%q err=%v", resErr.ExitCode, resErr.Stderr, err)
	}

	resCombined, err := Run(context.Background(), RunSpec{
		Path:          "/bin/sh",
		Args:          []string{"-c", "printf 'out:'; printf 'err' >&2; exit 3"},
		Timeout:       5 * time.Second,
		CombineOutput: true,
	})
	if err == nil {
		t.Fatal("expected combined non-zero exit error")
	}
	if resCombined.ExitCode != 3 || string(resCombined.Stdout) != "out:err" || len(resCombined.Stderr) != 0 {
		t.Fatalf("unexpected combined result: exit=%d stdout=%q stderr=%q", resCombined.ExitCode, resCombined.Stdout, resCombined.Stderr)
	}
}

func TestRunRejectsEmptyPath(t *testing.T) {
	if _, err := Run(context.Background(), RunSpec{}); err == nil {
		t.Fatal("expected error for empty Path")
	}
}
