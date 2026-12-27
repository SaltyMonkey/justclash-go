package orchestrator

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	network "github.com/SaltyMonkey/justclash-go/src/app/network"
	workdir "github.com/SaltyMonkey/justclash-go/src/app/workdir"
	"github.com/SaltyMonkey/justclash-go/src/internal/logging"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
	unixhttp "github.com/SaltyMonkey/justclash-go/src/internal/unixhttp"
)

func TestReconcileFailureStatus(t *testing.T) {
	o := &Orchestrator{opts: Options{ConfigPath: filepath.Join(t.TempDir(), "missing")}}
	o.mu.Lock()
	defer o.mu.Unlock()

	var failure *exitError
	if _, err := o.reconcileLocked(t.Context(), true); !errors.As(err, &failure) || failure.reason != "config_failure" {
		t.Fatal("expected initial config load failure to be classified")
	}
	if len(o.events.snapshot(0)) != 0 {
		t.Fatal("initial validation failure recorded as reload")
	}
	if st := o.statusSnapshot(); !st.LastReloadAt.IsZero() || st.LastReloadError != "" {
		t.Fatal("initial failure was recorded as a reload")
	}

	o.recordReconcileStatus(true, "previous", []string{"active"}, nil)
	err := o.reloadLocked(t.Context())
	if err == nil {
		t.Fatal("expected reload to fail")
	}
	if history := o.events.snapshot(0); len(history) != 1 || history[0].Type != eventReloadFailed {
		t.Fatal("missing failed reload event")
	} else if _, ok := history[0].Timings["prepare_ms"]; !ok || len(history[0].Timings) != 1 || history[0].Reason != "prepare" {
		t.Fatal("expected only the failed preparation stage")
	}
	st := o.statusSnapshot()
	if st.LastReloadAt.IsZero() || st.LastReloadError != err.Error() {
		t.Fatal("reload status did not capture the returned error")
	}
	if st.ConfigFingerprint != "previous" || !slices.Equal(st.ActiveRulesets, []string{"active"}) {
		t.Fatal("failed reload replaced the last successful configuration status")
	}
	if o.stopRequested.Load() {
		t.Fatal("config load failure requested shutdown")
	}
}

func TestPendingDataReload(t *testing.T) {
	dir := t.TempDir()
	o := &Orchestrator{
		opts: Options{ConfigPath: filepath.Join(dir, "missing"), RulesetsFile: filepath.Join(dir, "rules")},
		log:  logging.New(logging.Options{Procd: true}),
	}
	o.setStatusState("running")
	o.dataReloadPending = true
	o.setStatusBypassed(true)
	if err := o.reloadPendingDataLocked(t.Context()); err != nil || !o.dataReloadPending {
		t.Fatal("an update in bypass should stay pending")
	}
	o.setStatusBypassed(false)
	for range 2 {
		if err := o.reloadPendingDataLocked(t.Context()); err == nil || !o.dataReloadPending {
			t.Fatal("a failed reload must be retried even when the next download is identical")
		}
	}
}

func TestPromoteValidatedConfigInvalidatesPreviousFingerprint(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state.json")
	config := filepath.Join(dir, "config.json")
	o := &Orchestrator{opts: Options{StatePath: state, OutputConfigPath: config}}
	if err := os.WriteFile(config, []byte(`{"version":"A"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := workdir.SaveState(state, &workdir.State{
		ConfigFingerprint: "A", Layers: workdir.LayerHashes{Routing: "unchanged"},
	}); err != nil {
		t.Fatal(err)
	}
	prev, err := workdir.LoadState(state)
	if err != nil || !workdir.CanReuseConfig(prev, config, "A") {
		t.Fatalf("expected reusable initial config: %v", err)
	}
	candidate := config + ".new"
	if err := os.WriteFile(candidate, []byte(`{"version":"B"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := o.promoteValidatedConfig(candidate); err != nil {
		t.Fatal(err)
	}
	if prev.Layers.Routing != "unchanged" {
		t.Fatal("lost the in-memory layer hashes")
	}
	// Simulate failure before SaveState, followed by a return to settings A.
	st, err := workdir.LoadState(state)
	if !errors.Is(err, os.ErrNotExist) || workdir.CanReuseConfig(st, config, "A") {
		t.Fatalf("old fingerprint survived promotion: %v", err)
	}
	if data, err := os.ReadFile(config); err != nil || string(data) != `{"version":"B"}` {
		t.Fatalf("candidate was not promoted: %v", err)
	}
}

func TestPromotionBlockedByStateRemovalFailure(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config.json")
	// A nonempty directory cannot be removed even when the tests run as root.
	o := &Orchestrator{opts: Options{StatePath: dir, OutputConfigPath: config}}
	if err := os.WriteFile(config, []byte("A"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config+".new", []byte("B"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := o.promoteValidatedConfig(config + ".new"); err == nil {
		t.Fatal("expected invalidation error")
	}
	if data, err := os.ReadFile(config); err != nil || string(data) != "A" {
		t.Fatalf("original config was not preserved: %v", err)
	}
}

func TestInvalidateAfterFailure(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state.json")
	o := &Orchestrator{opts: Options{StatePath: state}}
	if err := workdir.SaveState(state, &workdir.State{ConfigFingerprint: "A"}); err != nil {
		t.Fatal(err)
	}
	cause := errors.New("network apply failed")
	o.opts.StatePath = dir
	var pathErr *os.PathError
	if err := o.invalidateAfterFailure(cause); !errors.Is(err, cause) || !errors.As(err, &pathErr) {
		t.Fatalf("expected both errors, got %v", err)
	}
	o.opts.StatePath = state
	if err := o.invalidateAfterFailure(cause); !errors.Is(err, cause) {
		t.Fatal("lost original apply error")
	}
	if _, err := os.Stat(state); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected invalidated state, got %v", err)
	}
}

type recordingNetwork struct {
	calls      []string
	applyErr   error
	cleanupErr error
}

func (m *recordingNetwork) Apply(context.Context, *workdir.State, *network.Spec, workdir.LayerHashes, bool) error {
	m.calls = append(m.calls, "apply")
	return m.applyErr
}

func (m *recordingNetwork) CompatFixes() {
	m.calls = append(m.calls, "compat")
}

func (m *recordingNetwork) StopWatcher() {
	m.calls = append(m.calls, "stop watcher")
}

func (m *recordingNetwork) Cleanup(context.Context) error {
	m.calls = append(m.calls, "cleanup")
	return m.cleanupErr
}

func TestNetworkManagerFailureAndShutdown(t *testing.T) {
	dir := t.TempDir()
	opts := Options{
		StatePath:          filepath.Join(dir, "state"),
		CoreUnixSocketPath: filepath.Join(dir, "core"),
		ControlSocketPath:  filepath.Join(dir, "control"),
		Logger:             logging.New(logging.Options{Procd: true}),
	}
	for _, path := range []string{opts.CoreUnixSocketPath, opts.ControlSocketPath} {
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	o := New(opts)
	cause := errors.New("injected failure")
	m := &recordingNetwork{
		applyErr:   &network.ApplyError{Component: "dnsmasq", Err: cause},
		cleanupErr: errors.New("incomplete cleanup"),
	}
	o.network = m
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	o.cancelRun = cancel
	o.mu.Lock()
	err := o.reconcileNetworkLocked(ctx, nil, &runtimeSnapshot{}, false)
	o.mu.Unlock()
	var failure *exitError
	if !errors.Is(err, cause) || !errors.As(context.Cause(ctx), &failure) ||
		failure.reason != "network_failure" || failure.component != "dnsmasq" {
		t.Fatalf("unexpected network error or stop cause: %v, %v", err, context.Cause(ctx))
	}
	o.shutdown(t.Context())
	if !slices.Equal(m.calls, []string{"apply", "stop watcher", "cleanup"}) {
		t.Fatalf("unexpected call order: %v", m.calls)
	}
	for _, path := range []string{opts.CoreUnixSocketPath, opts.ControlSocketPath} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("socket cleanup failed: %v", err)
		}
	}
}

func TestBypassPropagatesNetworkCleanupFailure(t *testing.T) {
	o := New(Options{StatePath: filepath.Join(t.TempDir(), "state"), Logger: logging.New(logging.Options{Procd: true})})
	m := &recordingNetwork{cleanupErr: errors.New("incomplete cleanup")}
	o.network = m
	o.mu.Lock()
	err := o.bypassOnLocked(t.Context())
	o.mu.Unlock()
	if !errors.Is(err, m.cleanupErr) || o.statusSnapshot().Bypassed {
		t.Fatalf("unexpected bypass result: %v", err)
	}
	if !slices.Equal(m.calls, []string{"stop watcher", "cleanup"}) {
		t.Fatalf("unexpected call order: %v", m.calls)
	}
}

func TestReconcileNetworkInvalidatesStateOnlyOnFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	o := New(Options{StatePath: path, Logger: logging.New(logging.Options{Procd: true})})
	o.cancelRun = cancel
	o.setStatusState("running")
	o.mu.Lock()
	defer o.mu.Unlock()
	prev := &workdir.State{}
	if err := workdir.SaveState(path, prev); err != nil {
		t.Fatal(err)
	}
	snap := &runtimeSnapshot{}
	// Only the changed nftables layer reaches name validation, before any system call.
	snap.network.NFTables.TableName = "invalid name"
	if err := o.reconcileNetworkLocked(ctx, prev, snap, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("unchanged network lost saved state: %v", err)
	}

	snap.layers.Firewall = "changed"
	if err := o.applyNetworkLocked(t.Context(), prev, snap, false); err == nil {
		t.Fatal("expected invalid table name to fail")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("apply unexpectedly invalidated state: %v", err)
	}
	if ctx.Err() != nil {
		t.Fatal("shutdown requested outside reconciliation")
	}
	err := o.reconcileNetworkLocked(ctx, prev, snap, false)
	if err == nil {
		t.Fatal("reconcile lost the network error")
	}
	o.requestStop(nil)
	if !errors.Is(stopCause(ctx), err) || o.statusSnapshot().State != "stopping" {
		t.Fatal("manual stop replaced the network failure or stopping status")
	}
	var failure *exitError
	if !errors.As(stopCause(ctx), &failure) || failure.reason != "network_failure" || failure.component != "nftables" {
		t.Fatal("network failure lost its component")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected invalidated state, got %v", err)
	}
}

func TestBuildSnapshotLayerHashes(t *testing.T) {
	baseCfg := `
config main 'settings'
    option ipv6_enabled '0'
    option nft_apply_changes '1'
    option dnsmasq_apply_changes '1'
    option pbr_priority '169'
    option mihomo_mem_limit '64'
    option mihomo_gogc '50'
    option mihomo_disable_system_ca '1'

config proxy 'proxy'
    option tproxy_port '7893'
    option dns_listen_port '7894'
    option fake_ip_range '198.18.0.1/16'
`
	cfg, err := uci.ParseString(baseCfg)
	if err != nil {
		t.Fatal(err)
	}
	opts := DefaultOptions()
	opts.CorePath = filepath.Join(t.TempDir(), "mihomo")

	safePaths := []string{"/etc/justclash/dashboard"}
	s1, err := buildSnapshot(cfg, opts, "127.0.0.1", []string{"1.1.1.0/24"}, nil, []workdir.IPCIDRRuleset{{Name: "cf", URL: "https://example.com/cf.list"}}, safePaths)
	if err != nil {
		t.Fatalf("buildSnapshot failed: %v", err)
	}
	if !slices.Equal(s1.coreSpec.env(), []string{"GOMEMLIMIT=64MiB", "GOGC=50", "DISABLE_SYSTEM_CA=1", "SAFE_PATHS=/etc/justclash/dashboard"}) {
		t.Fatalf("unexpected core env: %v", s1.coreSpec.env())
	}
	unlimitedEnv := (coreProcessSpec{MemLimitMiB: 0, GOGC: 50}).env()
	if !slices.Equal(unlimitedEnv, []string{"GOMEMLIMIT=off", "GOGC=50"}) {
		t.Fatalf("unexpected unlimited core env: %v", unlimitedEnv)
	}

	// Changing only StaticIPs must NOT change any layer hash (so nftables uses UpdateStaticSets).
	s2, err := buildSnapshot(cfg, opts, "127.0.0.1", []string{"8.8.8.0/24"}, nil, []workdir.IPCIDRRuleset{{Name: "cf", URL: "https://example.com/cf.list"}}, safePaths)
	if err != nil {
		t.Fatal(err)
	}
	if s1.layers != s2.layers {
		t.Fatalf("expected identical layer hashes when only StaticIPs change:\n  s1=%+v\n  s2=%+v", s1.layers, s2.layers)
	}

	// Changing dns_listen_port must update core_process and dnsmasq, leaving routing and nftables unchanged.
	cfgPort := `
config main 'settings'
    option ipv6_enabled '0'
    option nft_apply_changes '1'
    option dnsmasq_apply_changes '1'
    option pbr_priority '169'
    option mihomo_mem_limit '64'
    option mihomo_gogc '50'
    option mihomo_disable_system_ca '1'

config proxy 'proxy'
    option tproxy_port '7893'
    option dns_listen_port '1053'
    option fake_ip_range '198.18.0.1/16'
`
	parsedPort, err := uci.ParseString(cfgPort)
	if err != nil {
		t.Fatal(err)
	}
	s3, err := buildSnapshot(parsedPort, opts, "127.0.0.1", []string{"1.1.1.0/24"}, nil, []workdir.IPCIDRRuleset{{Name: "cf", URL: "https://example.com/cf.list"}}, safePaths)
	if err != nil {
		t.Fatal(err)
	}
	if s1.layers.CoreProcess == s3.layers.CoreProcess || s1.layers.DNS == s3.layers.DNS {
		t.Fatal("expected CoreProcess and DNSMasq hashes to change on dns_listen_port change")
	}
	if s1.layers.Routing != s3.layers.Routing || s1.layers.Firewall != s3.layers.Firewall {
		t.Fatal("expected Routing and NFTables hashes unchanged on dns_listen_port change")
	}
}

func TestResolveControllerBindAddrUnspecified(t *testing.T) {
	addr, err := ResolveControllerBindAddr("-")
	if err != nil || addr != "127.0.0.1" {
		t.Fatalf("ResolveControllerBindAddr(-) = (%q, %v), want (127.0.0.1, nil)", addr, err)
	}
}

func TestBuildSafePaths(t *testing.T) {
	opts := DefaultOptions()
	opts.UserRulesetsFile = ""
	opts.UserBlockRulesetsFile = ""
	paths := buildSafePaths(opts, true, "/etc/justclash/api-cert.pem", "/etc/justclash/api-key.pem", true, nil)
	want := []string{
		"/etc/justclash/dashboard",
		"/etc/justclash/api-cert.pem",
		"/etc/justclash/api-key.pem",
		"/etc/justclash/rules",
	}
	if !slices.Equal(paths, want) {
		t.Fatalf("buildSafePaths() = %v, want %v", paths, want)
	}
}

func TestControlNetworkFailure(t *testing.T) {
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	dir := t.TempDir()
	sock := filepath.Join(dir, "control.sock")
	// Invalidation must also fail because the directory contains the socket.
	o := New(Options{StatePath: dir, Logger: logging.New(logging.Options{Procd: true})})
	o.cancelRun = cancel
	o.setStatusState("running")
	srv, ln, err := startControlServer(sock, controlHandlers{
		onReload: func() error {
			o.mu.Lock()
			defer o.mu.Unlock()
			snap := &runtimeSnapshot{}
			snap.network.NFTables.TableName = "invalid name"
			snap.layers.Firewall = "changed"
			return o.reconcileNetworkLocked(ctx, &workdir.State{}, snap, false)
		},
		onStatus: o.statusSnapshot,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	defer srv.Close()
	if err := SendControl(t.Context(), sock, "reload"); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatal("expected a failed reload response")
	}
	var pathErr *os.PathError
	cause := stopCause(ctx)
	if !errors.As(cause, &pathErr) || !strings.Contains(cause.Error(), "invalid nftables table name") {
		t.Fatal("expected network and state invalidation errors in shutdown cause")
	}
	st, err := GetStatus(t.Context(), sock)
	if err != nil || st.State != "stopping" || st.Restarts != 0 {
		t.Fatal("expected stopping status without a restart")
	}
}

func TestControlStopDuringStartup(t *testing.T) {
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	o := &Orchestrator{cancelRun: cancel}
	o.initStatus()
	sock := filepath.Join(t.TempDir(), "control.sock")
	srv, ln, err := startControlServer(sock, controlHandlers{
		onStop:   func() { o.requestStop(nil) },
		onStatus: o.statusSnapshot,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	defer srv.Close()
	if err := SendControl(t.Context(), sock, "stop"); err != nil {
		t.Fatal(err)
	}
	o.requestStop(errors.New("late failure"))
	o.markRunning(Event{})
	if ctx.Err() == nil || stopCause(ctx) != nil {
		t.Fatal("manual stop should cancel the run without an error")
	}
	st, err := GetStatus(t.Context(), sock)
	if err != nil || st.State != "stopping" {
		t.Fatalf("status during shutdown: state=%q, err=%v", st.State, err)
	}
}

func TestControlServerStatusAndNotReadyReload(t *testing.T) {
	sockPath := filepath.Join(t.TempDir(), "sub", "control.sock")
	stopped := make(chan struct{}, 1)
	startedAt := time.Now().Add(-10 * time.Second).UTC()
	lastReload := time.Now().Add(-2 * time.Second).UTC()

	repaired := make(chan struct{}, 1)
	coreRestarted := make(chan struct{}, 1)
	bypassOn := make(chan struct{}, 1)
	bypassOff := make(chan struct{}, 1)
	dataUpdate := make(chan struct{}, 1)
	backedUp := make(chan struct{}, 1)
	dataUpdateCalls := 0
	srv, ln, err := startControlServer(sockPath, controlHandlers{
		onReload: func() error {
			return errControlNotReady
		},
		onRepair: func() error {
			repaired <- struct{}{}
			return nil
		},
		onCoreRestart: func() error {
			coreRestarted <- struct{}{}
			return nil
		},
		onBypassOn: func() error {
			bypassOn <- struct{}{}
			return nil
		},
		onBypassOff: func() error {
			bypassOff <- struct{}{}
			return nil
		},
		onDataUpdate: func() error {
			dataUpdateCalls++
			if dataUpdateCalls > 1 {
				return errControlBusy
			}
			dataUpdate <- struct{}{}
			return nil
		},
		onBackup: func() error {
			backedUp <- struct{}{}
			return nil
		},
		onConfigServiceRedacted: func() (string, error) {
			return "service-redacted", nil
		},
		onConfigMihomoRedacted: func() (string, error) {
			return "{\"secret\":\"***REDACTED***\"}\n", nil
		},
		onStop: func() {
			stopped <- struct{}{}
		},
		onStatus: func() Status {
			return Status{
				State:             "starting",
				OrchestratorPID:   123,
				MihomoPID:         456,
				StartedAt:         startedAt,
				UptimeSeconds:     10,
				Restarts:          1,
				ConfigFingerprint: "abc123",
				ActiveRulesets:    []string{"telegram-ipcidr"},
				LastReloadAt:      lastReload,
				LastReloadError:   "boom",
				Bypassed:          true,
			}
		},
	})
	if err != nil {
		t.Fatalf("startControlServer failed: %v", err)
	}
	defer func() {
		_ = srv.Close()
		_ = ln.Close()
	}()

	st, err := GetStatus(context.Background(), sockPath)
	if err != nil {
		t.Fatalf("GetStatus failed: %v", err)
	}
	if st.State != "starting" || st.OrchestratorPID != 123 || st.MihomoPID != 456 || st.Restarts != 1 || st.LastReloadError != "boom" || !st.Bypassed {
		t.Fatalf("unexpected status: %+v", st)
	}
	if !slices.Equal(st.ActiveRulesets, []string{"telegram-ipcidr"}) {
		t.Fatalf("unexpected active rulesets: %v", st.ActiveRulesets)
	}

	if err := SendControl(context.Background(), sockPath, "reload"); err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("expected HTTP 503 on not-ready reload, got: %v", err)
	}
	if err := SendControl(context.Background(), sockPath, "repair"); err != nil {
		t.Fatalf("SendControl(repair) failed: %v", err)
	}
	select {
	case <-repaired:
	case <-time.After(2 * time.Second):
		t.Fatal("expected repair callback to be invoked")
	}
	if err := SendControl(context.Background(), sockPath, "core/restart"); err != nil {
		t.Fatalf("SendControl(core/restart) failed: %v", err)
	}
	select {
	case <-coreRestarted:
	case <-time.After(2 * time.Second):
		t.Fatal("expected core/restart callback to be invoked")
	}
	if err := SendControl(context.Background(), sockPath, "bypass/on"); err != nil {
		t.Fatalf("SendControl(bypass/on) failed: %v", err)
	}
	select {
	case <-bypassOn:
	case <-time.After(2 * time.Second):
		t.Fatal("expected bypass/on callback to be invoked")
	}
	if err := SendControl(context.Background(), sockPath, "bypass/off"); err != nil {
		t.Fatalf("SendControl(bypass/off) failed: %v", err)
	}
	select {
	case <-bypassOff:
	case <-time.After(2 * time.Second):
		t.Fatal("expected bypass/off callback to be invoked")
	}
	if err := SendControl(context.Background(), sockPath, "data/update"); err != nil {
		t.Fatalf("SendControl(data/update) failed: %v", err)
	}
	select {
	case <-dataUpdate:
	case <-time.After(2 * time.Second):
		t.Fatal("expected data/update callback to be invoked")
	}
	if err := SendControl(context.Background(), sockPath, "data/update"); err == nil || !strings.Contains(err.Error(), "409") {
		t.Fatalf("expected HTTP 409 on busy data/update, got: %v", err)
	}
	if err := SendControl(context.Background(), sockPath, "backup"); err != nil {
		t.Fatalf("SendControl(backup) failed: %v", err)
	}
	select {
	case <-backedUp:
	case <-time.After(2 * time.Second):
		t.Fatal("expected backup callback to be invoked")
	}
	if code, body, err := unixhttp.Do(context.Background(), sockPath, http.MethodGet, "/config/service/redacted", nil, 2*time.Second, 4096); err != nil || code != http.StatusOK || string(body) != "service-redacted" {
		t.Fatalf("GET /config/service/redacted = (%d, %q, %v)", code, string(body), err)
	}
	if code, body, err := unixhttp.Do(context.Background(), sockPath, http.MethodGet, "/config/mihomo/redacted", nil, 2*time.Second, 4096); err != nil || code != http.StatusOK || string(body) != "{\"secret\":\"***REDACTED***\"}\n" {
		t.Fatalf("GET /config/mihomo/redacted = (%d, %q, %v)", code, string(body), err)
	}
	if err := SendControl(context.Background(), sockPath, "stop"); err != nil {
		t.Fatalf("SendControl(stop) failed: %v", err)
	}
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("expected stop callback to be invoked")
	}
}

func TestRetryBackoff(t *testing.T) {
	cases := []struct {
		failures int
		want     time.Duration
	}{
		{0, time.Second},
		{1, time.Second},
		{2, 3 * time.Second},
		{3, 10 * time.Second},
		{10, 10 * time.Second},
	}
	for _, tc := range cases {
		if got := retryBackoff(tc.failures); got != tc.want {
			t.Errorf("retryBackoff(%d) = %s, want %s", tc.failures, got, tc.want)
		}
	}
}

func TestControllerIPWatcherDebounceAndChange(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var mu sync.Mutex
	var current string
	var resolveErr error
	setState := func(ip string, err error) {
		mu.Lock()
		current = ip
		resolveErr = err
		mu.Unlock()
	}
	changes := make(chan string, 2)
	resolved := make(chan struct{}, 4)

	w := newControllerIPWatcher("br-lan", "192.168.1.1", func(iface, oldIP, newIP string) {
		changes <- iface + ":" + oldIP + "->" + newIP
	})
	w.debounce = 20 * time.Millisecond
	w.linkIndex = 7
	w.lookupIndexFn = func(_ string) int { return 7 }
	w.resolveFn = func(_ string) (string, error) {
		mu.Lock()
		ip, err := current, resolveErr
		mu.Unlock()
		select {
		case resolved <- struct{}{}:
		default:
		}
		return ip, err
	}
	defer w.Close()

	if w.matchesLinkIndex(9) {
		t.Fatal("expected unrelated LinkIndex 9 to be ignored when watching LinkIndex 7")
	}
	if !w.matchesLinkIndex(7) {
		t.Fatal("expected matching LinkIndex 7 to pass filter")
	}

	// Temporary lookup failure must not trigger reload.
	setState("", context.DeadlineExceeded)
	w.scheduleCheck(ctx)
	select {
	case <-resolved:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("timed out waiting for error lookup")
	}
	select {
	case got := <-changes:
		t.Fatalf("unexpected change on error: %s", got)
	case <-time.After(60 * time.Millisecond):
	}

	// Same IP must not trigger reload.
	setState("192.168.1.1", nil)
	w.scheduleCheck(ctx)
	select {
	case <-resolved:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("timed out waiting for same-IP lookup")
	}
	select {
	case got := <-changes:
		t.Fatalf("unexpected change on same IP: %s", got)
	case <-time.After(60 * time.Millisecond):
	}

	// Burst of events must coalesce into a single callback with the new IP.
	setState("192.168.2.1", nil)
	w.scheduleCheck(ctx)
	w.scheduleCheck(ctx)
	w.scheduleCheck(ctx)
	select {
	case got := <-changes:
		if got != "br-lan:192.168.1.1->192.168.2.1" {
			t.Fatalf("got %q, want br-lan:192.168.1.1->192.168.2.1", got)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("timed out waiting for debounced IP change")
	}
	select {
	case got := <-changes:
		t.Fatalf("expected debounced single callback, got extra %q", got)
	case <-time.After(60 * time.Millisecond):
	}

	// Updating target switches tracked interface and baseline IP.
	if !w.SetTarget("wan", "10.0.0.1") {
		t.Fatal("expected SetTarget to report interface change")
	}
	if w.SetTarget("wan", "10.0.0.2") {
		t.Fatal("expected SetTarget with same interface to return false")
	}
}
