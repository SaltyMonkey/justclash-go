package preflight

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCheckPortCollisions(t *testing.T) {
	if err := CheckPortCollisions(7893, 7894, 9090, 0, 0); err != nil {
		t.Fatalf("unexpected collision error: %v", err)
	}
	if err := CheckPortCollisions(7893, 9090, 7893); err == nil {
		t.Fatal("expected collision error for duplicate port 7893")
	}
}

func TestListeningPortsInAndOccupancy(t *testing.T) {
	dir := t.TempDir()
	// 1ED5 = 7893 (LISTEN), 1ED6 = 7894 (ESTABLISHED -> ignored)
	tcpContent := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:1ED5 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 100 1 0 100 0 0 10 0
   1: 0100007F:1ED6 08080808:01BB 01 00000000:00000000 00:00000000 00000000     0        0 101 1 0 100 0 0 10 0
`
	// 041D = 1053 (unbound UDP state 07, remote port 0000), 2382 = 9090 (connected UDP -> ignored)
	udpContent := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops
   0: 0100007F:041D 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 102 2 0 0
   1: 0100007F:2382 01010101:0035 07 00000000:00000000 00:00000000 00000000     0        0 103 2 0 0
`
	if err := os.WriteFile(filepath.Join(dir, "tcp"), []byte(tcpContent), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "udp"), []byte(udpContent), 0o600); err != nil {
		t.Fatal(err)
	}

	ports, err := ListeningPortsIn(dir)
	if err != nil {
		t.Fatalf("ListeningPortsIn failed: %v", err)
	}
	if _, ok := ports[7893]; !ok {
		t.Fatalf("expected TCP 7893 listening, got %v", ports)
	}
	if _, ok := ports[7894]; ok {
		t.Fatalf("expected established TCP 7894 ignored, got %v", ports)
	}
	if _, ok := ports[1053]; !ok {
		t.Fatalf("expected UDP 1053 listening, got %v", ports)
	}
	if _, ok := ports[9090]; ok {
		t.Fatalf("expected connected UDP 9090 ignored, got %v", ports)
	}

	if err := checkPortsOccupancyIn(context.Background(), dir, []int{7894, 9090}, []time.Duration{time.Millisecond}, nil); err != nil {
		t.Fatalf("expected free ports, got %v", err)
	}
	var noRetryWarns int
	err = checkPortsOccupancyIn(context.Background(), dir, []int{7893}, nil, func(string, ...any) { noRetryWarns++ })
	if err == nil || !strings.Contains(err.Error(), "7893") || noRetryWarns != 0 {
		t.Fatalf("expected immediate failure without retries, got err=%v warns=%d", err, noRetryWarns)
	}
	var gotDelays []time.Duration
	err = checkPortsOccupancyIn(
		context.Background(),
		dir,
		[]int{7893},
		[]time.Duration{time.Millisecond, 2 * time.Millisecond, 3 * time.Millisecond},
		func(_ string, args ...any) {
			gotDelays = append(gotDelays, args[1].(time.Duration))
		},
	)
	if err == nil || !strings.Contains(err.Error(), "7893") || len(gotDelays) != 3 ||
		gotDelays[0] != time.Millisecond || gotDelays[1] != 2*time.Millisecond || gotDelays[2] != 3*time.Millisecond {
		t.Fatalf("expected busy port 7893 with delays [1ms 2ms 3ms], got err=%v delays=%v", err, gotDelays)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := checkPortsOccupancyIn(ctx, dir, []int{7893}, []time.Duration{time.Second}, nil); err == nil {
		t.Fatal("expected context error on canceled retry")
	}
}

func TestCheckRequirementsAndConflicts(t *testing.T) {
	dir := t.TempDir()
	core := filepath.Join(dir, "mihomo")
	if err := CheckRequirements(core, "definitely_missing_jc_tool_xyz"); err == nil {
		t.Fatal("expected error for missing core and tool")
	}
	if err := os.WriteFile(core, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CheckRequirements(core); err == nil {
		t.Fatal("expected error for non-executable core")
	}
	if err := os.Chmod(core, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := CheckRequirements(core); err != nil {
		t.Fatalf("expected executable core to pass, got %v", err)
	}

	resolvLocal := filepath.Join(dir, "resolv-local.conf")
	if err := os.WriteFile(resolvLocal, []byte("# comment\nnameserver 127.0.0.1\nnameserver ::1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if warns := CheckConflicts(resolvLocal, filepath.Join(dir, "zapret")); len(warns) != 0 {
		t.Fatalf("expected no warnings, got %v", warns)
	}

	resolvExt := filepath.Join(dir, "resolv-ext.conf")
	svc := filepath.Join(dir, "zapret")
	if err := os.WriteFile(resolvExt, []byte("nameserver 1.1.1.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(svc, []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	warns := CheckConflicts(resolvExt, svc)
	if len(warns) != 2 {
		t.Fatalf("expected 2 warnings (external DNS + zapret), got %v", warns)
	}
}

func TestCheckConflictsScannerError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "resolv.conf")
	if warnings := CheckConflicts(path); len(warnings) != 0 {
		t.Fatal("missing optional file should be ignored")
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("x", bufio.MaxScanTokenSize+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := filepath.Join(dir, "test-service")
	if err := os.WriteFile(svc, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	warnings := CheckConflicts(path, svc)
	if len(warnings) != 2 || !strings.Contains(warnings[0], "cannot check nameservers") || !strings.Contains(warnings[1], "test-service") {
		t.Fatal("expected a read warning followed by the service conflict")
	}
}
