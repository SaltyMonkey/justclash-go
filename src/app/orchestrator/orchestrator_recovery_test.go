package orchestrator

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	core "github.com/SaltyMonkey/justclash-go/src/app/core"
	workdir "github.com/SaltyMonkey/justclash-go/src/app/workdir"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

func writeSleepScript(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fake-mihomo.sh")
	body := "#!/bin/sh\nexec sleep 30\n"
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRecoverCoreSupersededLimitResetAndStartFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	dir := t.TempDir()
	fakeCore := writeSleepScript(t)
	o := &Orchestrator{
		opts: Options{
			CorePath:           fakeCore,
			WorkdirPath:        dir,
			OutputConfigPath:   filepath.Join(dir, "config.json"),
			CoreUnixSocketPath: filepath.Join(dir, "mihomo.sock"),
		},
		log:           logging.New(logging.Options{Procd: true}),
		healthResetCh: make(chan struct{}, 1),
	}
	o.initStatus()
	o.currentCoreSpec = &coreProcessSpec{CorePath: fakeCore, GOGC: 50}
	defer func() {
		o.mu.Lock()
		o.stopCoreLocked(context.Background())
		o.mu.Unlock()
	}()

	// Case 1: superseded start does not consume a retry or stop the orchestrator.
	oldStart := time.Now().Add(-5 * time.Second)
	o.nextCoreGen = 2
	o.coreRestarts = 1
	keep, err := o.recoverCore(ctx, 1, oldStart, eventCoreExited, 2)
	if !keep || err != nil || o.coreRestarts != 1 {
		t.Fatalf("superseded recoverCore = (%t, %v), restarts=%d", keep, err, o.coreRestarts)
	}

	// Case 2: reaching maxAttempts stops with core_restart_limit.
	nowStart := time.Now()
	o.nextCoreGen = 2
	o.coreRestarts = 2
	keep, err = o.recoverCore(ctx, 2, nowStart, eventCoreExited, 3)
	var exitErr *exitError
	if keep || !errors.As(err, &exitErr) || exitErr.reason != "core_restart_limit" {
		t.Fatalf("limit recoverCore = (%t, %v), want core_restart_limit", keep, err)
	}
	if o.statusSnapshot().State != "stopping" {
		t.Fatalf("expected stopping state at restart limit, got %q", o.statusSnapshot().State)
	}

	// Case 3a: unresponsive core that never passed CheckHealth does not reset even after CoreHealthyThreshold.
	o.setStatusState("running")
	unhealthyStart := time.Now().Add(-policy.CoreHealthyThreshold - time.Second)
	o.nextCoreGen = 3
	o.core = &coreInstance{gen: 3, startedAt: unhealthyStart, healthy: false}
	o.coreRestarts = 2
	keep, err = o.recoverCore(ctx, 3, unhealthyStart, eventCoreUnresponsive, 3)
	if keep || !errors.As(err, &exitErr) || exitErr.reason != "core_restart_limit" {
		t.Fatalf("unhealthy unresponsive recoverCore = (%t, %v), want core_restart_limit", keep, err)
	}
	if o.core != nil {
		t.Fatal("expected hung core instance to be cleared by stopCoreLocked")
	}
	if o.statusSnapshot().State != "stopping" {
		t.Fatalf("expected stopping state for unhealthy unresponsive limit, got %q", o.statusSnapshot().State)
	}

	// Case 3b: unresponsive core that previously passed CheckHealth resets attempt counter to 1 and restarts.
	o.setStatusState("running")
	healthyStart := time.Now().Add(-policy.CoreHealthyThreshold - time.Second)
	o.nextCoreGen = 4
	o.core = &coreInstance{gen: 4, startedAt: healthyStart, healthy: true}
	o.coreRestarts = 2
	begin := time.Now()
	keep, err = o.recoverCore(ctx, 4, healthyStart, eventCoreUnresponsive, 3)
	elapsed := time.Since(begin)
	if !keep || err != nil || o.coreRestarts != 1 {
		t.Fatalf("healthy reset recoverCore = (%t, %v), restarts=%d, want (true, nil, 1)", keep, err, o.coreRestarts)
	}
	if elapsed < 900*time.Millisecond {
		t.Fatalf("expected ~1s backoff delay on reset attempt 1, got %s", elapsed)
	}
	if o.statusSnapshot().Restarts != 1 || o.core == nil || o.core.gen != 5 || o.core.healthy {
		t.Fatalf("expected restarted unhealthy core gen=5 and status.Restarts=1, got status=%+v core=%+v", o.statusSnapshot(), o.core)
	}
	select {
	case <-o.healthResetCh:
	default:
		t.Fatal("expected restartCoreLocked to signal healthResetCh")
	}

	// Case 3c: manual restart resets coreRestarts budget and signals healthResetCh.
	o.mu.Lock()
	err = o.restartCurrentCoreLocked(ctx)
	o.mu.Unlock()
	if err != nil || o.coreRestarts != 0 || o.core == nil || o.core.gen != 6 {
		t.Fatalf("manual restart = (%v), restarts=%d core=%+v", err, o.coreRestarts, o.core)
	}
	select {
	case <-o.healthResetCh:
	default:
		t.Fatal("expected restartCurrentCoreLocked to signal healthResetCh")
	}

	// Case 4: failure to launch core exits immediately with core_start_failure.
	o.opts.CorePath = filepath.Join(dir, "missing-mihomo")
	failedGen := o.core.gen
	startStamp := o.core.startedAt
	o.coreRestarts = 0
	keep, err = o.recoverCore(ctx, failedGen, startStamp, eventCoreExited, 3)
	if keep || !errors.As(err, &exitErr) || exitErr.reason != "core_start_failure" {
		t.Fatalf("start failure recoverCore = (%t, %v), want core_start_failure", keep, err)
	}
}

func TestCoreCheckHealthHungAndRecovery(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "mihomo.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	hang := make(chan struct{})
	var failMode atomic.Bool
	failMode.Store(true)
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if failMode.Load() {
				select {
				case <-hang:
				case <-r.Context().Done():
				}
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"version":"v1.19.35-slim"}`))
		}),
	}
	go func() { _ = srv.Serve(ln) }()
	defer func() {
		close(hang)
		_ = srv.Close()
	}()

	failures := 0
	for i := 1; i <= policy.CoreHealthMaxFailures; i++ {
		if err := core.CheckHealth(context.Background(), sock, 100*time.Millisecond); err == nil {
			t.Fatalf("attempt %d: expected timeout error from hung unix socket", i)
		}
		failures++
	}
	if failures != policy.CoreHealthMaxFailures {
		t.Fatalf("failures = %d, want %d", failures, policy.CoreHealthMaxFailures)
	}

	failMode.Store(false)
	if err := core.CheckHealth(context.Background(), sock, time.Second); err != nil {
		t.Fatalf("expected health check recovery after hang cleared, got %v", err)
	}
}

func TestControllerIPWatcherWithAPITLSAndLifecycle(t *testing.T) {
	cfg1, err := uci.ParseString(`
config main 'settings'
    option nft_apply_changes '0'
    option dnsmasq_apply_changes '0'
config proxy 'proxy'
    option api_tls '1'
    option api_tls_cert '/etc/justclash/api-cert.pem'
    option api_tls_key '/etc/justclash/api-key.pem'
    option controller_bind_interface 'br-lan'
    option tproxy_port '7893'
    option dns_listen_port '7894'
`)
	if err != nil {
		t.Fatal(err)
	}
	opts := DefaultOptions()
	opts.CorePath = filepath.Join(t.TempDir(), "mihomo")
	opts.UserRulesetsFile = ""
	opts.UserBlockRulesetsFile = ""
	safePaths := buildSafePaths(opts, true, "/etc/justclash/api-cert.pem", "/etc/justclash/api-key.pem", false, nil)
	if !slices.Contains(safePaths, "/etc/justclash/api-cert.pem") || !slices.Contains(safePaths, "/etc/justclash/api-key.pem") {
		t.Fatalf("expected TLS cert/key in safePaths, got %v", safePaths)
	}
	s1, err := buildSnapshot(cfg1, opts, "192.168.88.1", nil, nil, nil, safePaths)
	if err != nil {
		t.Fatal(err)
	}
	s2, err := buildSnapshot(cfg1, opts, "192.168.88.2", nil, nil, nil, safePaths)
	if err != nil {
		t.Fatal(err)
	}
	if s1.layers.CoreProcess == s2.layers.CoreProcess {
		t.Fatal("expected CoreProcess hash change when controller bind IP changes under api_tls=1")
	}

	// handleControllerIPChange must ignore events when not running or stopping.
	o := &Orchestrator{
		opts: Options{ConfigPath: filepath.Join(t.TempDir(), "missing")},
		log:  logging.New(logging.Options{Procd: true}),
	}
	o.initStatus()
	o.setStatusState("starting")
	o.handleControllerIPChange(context.Background(), "br-lan", "192.168.88.1", "192.168.88.2")
	if o.statusSnapshot().LastReloadError != "" {
		t.Fatalf("expected IP change ignored while starting, got %q", o.statusSnapshot().LastReloadError)
	}
	o.setStatusState("running")
	o.stopRequested.Store(true)
	o.handleControllerIPChange(context.Background(), "br-lan", "192.168.88.1", "192.168.88.2")
	if o.statusSnapshot().LastReloadError != "" {
		t.Fatalf("expected IP change ignored while stopRequested, got %q", o.statusSnapshot().LastReloadError)
	}
}

func TestReconcileNetworkMidwayFailuresInvalidateAndStop(t *testing.T) {
	cases := []struct {
		name      string
		setupSnap func() *runtimeSnapshot
		wantComp  string
		wantSub   string
	}{
		{
			name: "nftables failure",
			setupSnap: func() *runtimeSnapshot {
				s := &runtimeSnapshot{}
				s.network.NFTables.ApplyChanges = true
				s.network.NFTables.TableName = "bad table name"
				s.layers.Firewall = "changed"
				return s
			},
			wantComp: "nftables",
			wantSub:  "invalid nftables table name",
		},
		{
			name: "dnsmasq failure",
			setupSnap: func() *runtimeSnapshot {
				s := &runtimeSnapshot{}
				s.network.NFTables.ApplyChanges = false
				s.network.DNSMasq.ApplyChanges = true
				s.network.DNSMasq.DNSListenPort = 0
				s.layers.DNS = "changed"
				return s
			},
			wantComp: "dnsmasq",
			wantSub:  "invalid dns listen port 0",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancelCause(context.Background())
			defer cancel(nil)

			statePath := filepath.Join(t.TempDir(), "state.json")
			if err := workdir.SaveState(statePath, &workdir.State{ConfigFingerprint: "old"}); err != nil {
				t.Fatal(err)
			}

			o := New(Options{StatePath: statePath, Logger: logging.New(logging.Options{Procd: true})})
			o.cancelRun = cancel
			o.initStatus()
			o.setStatusState("running")

			o.mu.Lock()
			err := o.reconcileNetworkLocked(ctx, &workdir.State{}, tc.setupSnap(), false)
			o.mu.Unlock()

			var exitErr *exitError
			if !errors.As(err, &exitErr) || exitErr.reason != "network_failure" || exitErr.component != tc.wantComp {
				t.Fatalf("err = %v, want network_failure/%s", err, tc.wantComp)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("err = %q, want substring %q", err.Error(), tc.wantSub)
			}
			if _, statErr := os.Stat(statePath); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("expected state.json invalidated on %s failure, stat err=%v", tc.wantComp, statErr)
			}
			if !o.stopRequested.Load() || o.statusSnapshot().State != "stopping" {
				t.Fatalf("expected stopRequested and state=stopping, got stop=%t state=%q", o.stopRequested.Load(), o.statusSnapshot().State)
			}
			if cause := stopCause(ctx); cause == nil || !strings.Contains(cause.Error(), tc.wantSub) {
				t.Fatalf("unexpected stop cause: %v", cause)
			}
		})
	}
}
