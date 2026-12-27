package cmd

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	constants "github.com/SaltyMonkey/justclash-go/src/app/constants"
	core "github.com/SaltyMonkey/justclash-go/src/app/core"
)

func TestVersionPackageCommand(t *testing.T) {
	var out bytes.Buffer
	root := NewRootCommand()
	root.SetOut(&out)
	root.SetArgs([]string{"version", "package"})

	if err := root.Execute(); err != nil {
		t.Fatalf("version package failed: %v", err)
	}
	if got := strings.TrimSpace(out.String()); got != constants.Version {
		t.Fatalf("version package = %q, want %q", got, constants.Version)
	}
}

func TestVersionCoreMissingBinary(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "mihomo")
	if got := core.ReadVersion(context.Background(), missing); got != constants.NoDataString {
		t.Fatalf("core.ReadVersion(missing) = %q, want %q", got, constants.NoDataString)
	}
}
