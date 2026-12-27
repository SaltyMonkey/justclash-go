package diag

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFirewallReportFormatting(t *testing.T) {
	for _, tc := range []struct {
		report string
		err    error
		want   string
	}{
		{"summary", nil, "summary\n"},
		{"summary\n", nil, "summary\n"},
		{"", nil, "\n"},
		{"partial", errors.New("unavailable"), "error: unavailable\n"},
	} {
		var b strings.Builder
		writeFirewallReport(&b, tc.report, tc.err)
		if b.String() != "\n=== NFTables ===\n"+tc.want {
			t.Errorf("unexpected firewall section %q", b.String())
		}
	}
}

func TestFirewallSnapshotAndCancellation(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	const script = `#!/bin/sh
echo "$*" >> "$0.calls"
echo '{"nftables":[]}'
`
	bin := filepath.Join(dir, "nft")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	opts := fillFullDefaults(FullOptions{})
	if _, err := inspectFirewall(t.Context(), &opts); err != nil {
		t.Fatal(err)
	}
	if exists, err := tableExists(t.Context(), opts.OrchestratorOptions); err != nil || !exists {
		t.Fatalf("expected the table from the shared snapshot, got %t, %v", exists, err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	standalone := fillOrchestratorDefaults(OrchestratorOptions{})
	if _, err := tableExists(ctx, standalone); !errors.Is(err, context.Canceled) {
		t.Fatalf("standalone table probe ignored cancellation: %v", err)
	}
	custom := fillFullDefaults(FullOptions{
		NFTablesReport: func(string, bool) (string, error) { return "custom", nil },
	})
	if report, err := inspectFirewall(ctx, &custom); err != nil || report != "custom" {
		t.Fatalf("custom report failed: %v", err)
	}
	if _, err := tableExists(ctx, custom.OrchestratorOptions); !errors.Is(err, context.Canceled) {
		t.Fatalf("custom report fallback ignored cancellation: %v", err)
	}
	calls, err := os.ReadFile(bin + ".calls")
	if err != nil || string(calls) != "-j list table inet "+opts.TableName+"\n" {
		t.Fatalf("expected one table query, got %q, %v", calls, err)
	}
}
