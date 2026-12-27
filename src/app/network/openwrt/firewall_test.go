package openwrt

import (
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	nftables "github.com/SaltyMonkey/justclash-go/src/app/network/openwrt/nftables"
	workdir "github.com/SaltyMonkey/justclash-go/src/app/workdir"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

func TestApplyFirewallTableProbe(t *testing.T) {
	const fakeNFT = `#!/bin/sh
echo "$1" >> "$0.calls"
case "$*" in
    "-j list tables") echo "$TABLES_JSON" ;;
    "-f -") while IFS= read -r line; do :; done ;;
    *) exit 1 ;;
esac
`
	const present = `{"nftables":[{"table":{"family":"inet","name":"test"}}]}`
	const absent = `{"nftables":[]}`
	prev := &workdir.State{}
	prev.Layers.Firewall = "current"
	staticChanged := *prev
	staticChanged.StaticIPs = []string{"old"}

	for _, tc := range []struct {
		name        string
		prev        *workdir.State
		force       bool
		tables      string
		wantCalls   string
		wantApplied bool
		wantErr     bool
	}{
		{"initial", nil, false, "", "-f", true, false},
		{"forced", prev, true, "", "-f", true, false},
		{"changed layer", &workdir.State{}, false, "", "-f", true, false},
		{"unchanged", prev, false, present, "-j", false, false},
		{"missing table", prev, false, absent, "-j\n-f", true, false},
		{"changed sets", &staticChanged, false, present, "-j\n-f", false, false},
		{"failed probe", prev, false, "invalid", "-j", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("PATH", dir)
			t.Setenv("TABLES_JSON", tc.tables)
			bin := filepath.Join(dir, "nft")
			if err := os.WriteFile(bin, []byte(fakeNFT), 0o700); err != nil {
				t.Fatal(err)
			}
			manager := New(logging.New(logging.Options{Procd: true}))
			cfg := &nftables.Config{}
			hash := "current"
			cfg.ApplyChanges = true
			cfg.TableName = "test"
			cfg.TProxyPort = 1234
			cfg.InputInterfaces = []string{"test0"}
			cfg.FakeIPRange = netip.PrefixFrom(netip.IPv4Unspecified(), 32).String()
			applied, err := manager.applyFirewall(t.Context(), tc.prev, cfg, hash, tc.force)
			if (err != nil) != tc.wantErr || applied != tc.wantApplied {
				t.Fatalf("unexpected result: applied=%t, err=%v", applied, err)
			}
			calls, err := os.ReadFile(bin + ".calls")
			if err != nil || strings.TrimSpace(string(calls)) != tc.wantCalls {
				t.Fatalf("unexpected nft calls %q, want %q", calls, tc.wantCalls)
			}
		})
	}
}

func TestDisabledNFTablesWithoutStateRequiresCleanup(t *testing.T) {
	manager := New(logging.New(logging.Options{Procd: true}))
	cfg := &nftables.Config{}
	// An invalid name makes Remove fail before any system command can run.
	cfg.TableName = "invalid name"
	if _, err := manager.applyFirewall(t.Context(), nil, cfg, "", false); err == nil {
		t.Fatal("skipped cleanup with unknown previous state")
	}
	if _, err := manager.applyFirewall(t.Context(), &workdir.State{}, cfg, "", false); err != nil {
		t.Fatalf("unchanged layer should have been skipped: %v", err)
	}
}
