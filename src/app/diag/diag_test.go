package diag

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	workdir "github.com/SaltyMonkey/justclash-go/src/app/workdir"
	internalnetlink "github.com/SaltyMonkey/justclash-go/src/internal/netlink"
	process "github.com/SaltyMonkey/justclash-go/src/internal/process"
)

type fakeNetlinkManager struct {
	rules4    []internalnetlink.Rule
	rules6    []internalnetlink.Rule
	rules6Err error
	routes    []internalnetlink.Route
}

func (f *fakeNetlinkManager) LinkIndexByName(string) (int, error) { return 1, nil }
func (f *fakeNetlinkManager) ListRoutes(int) ([]internalnetlink.Route, error) {
	return f.routes, nil
}
func (f *fakeNetlinkManager) AddRoute(internalnetlink.Route) error { return errors.New("unexpected") }
func (f *fakeNetlinkManager) DelRoute(internalnetlink.Route) error { return errors.New("unexpected") }
func (f *fakeNetlinkManager) ListRules(family int) ([]internalnetlink.Rule, error) {
	if family == syscall.AF_INET6 {
		return f.rules6, f.rules6Err
	}
	return f.rules4, nil
}
func (f *fakeNetlinkManager) AddRule(internalnetlink.Rule) error { return errors.New("unexpected") }
func (f *fakeNetlinkManager) DelRule(internalnetlink.Rule) error { return errors.New("unexpected") }
func (f *fakeNetlinkManager) Close()                             {}

func TestInspectRoutes(t *testing.T) {
	mask := uint32(4)
	mgr := &fakeNetlinkManager{
		rules4: []internalnetlink.Rule{
			{Priority: 169, Table: 100, Mark: 4, Mask: &mask},
			{Priority: 32766, Table: 254}, // unrelated, must be filtered out
		},
		rules6Err: syscall.EAFNOSUPPORT,
		routes: []internalnetlink.Route{
			{
				Family:    syscall.AF_INET,
				Type:      syscall.RTN_LOCAL,
				Dst:       &net.IPNet{IP: net.IPv4zero.To4(), Mask: net.CIDRMask(0, 32)},
				LinkIndex: 1,
				Table:     100,
			},
			{
				Family: syscall.AF_INET,
				Type:   syscall.RTN_UNICAST,
				Table:  254, // unrelated
			},
		},
	}

	out, err := InspectRoutes(mgr, 100, 4)
	if err != nil {
		t.Fatalf("InspectRoutes failed: %v", err)
	}
	for _, tc := range []struct {
		table int
		mark  uint32
	}{{0, 0}, {100, 0}, {0, 4}} {
		got, err := InspectRoutes(mgr, tc.table, tc.mark)
		if err != nil {
			t.Fatal(err)
		}
		if got != out {
			t.Errorf("routing defaults differ for table %d and mark %d", tc.table, tc.mark)
		}
	}
	for _, want := range []string{
		"Policy routing (table 100, fwmark 0x4):",
		"ipv6 policy routing unsupported by kernel",
		"ipv4  priority=169  fwmark=0x4/0x4  table=100",
		"ipv4  local  0.0.0.0/0  dev ",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "32766") || strings.Contains(out, "table=254") {
		t.Errorf("unrelated rule/route leaked into output:\n%s", out)
	}
}

func TestInspectOrchestrator(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	statePath := filepath.Join(dir, "state.json")
	if err := os.WriteFile(cfgPath, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := workdir.SaveState(statePath, &workdir.State{
		ConfigFingerprint: "abcdef1234567890",
		Layers: workdir.LayerHashes{
			DNS:         "1111111111111111",
			Routing:     "2222222222222222",
			Firewall:    "3333333333333333",
			CoreProcess: "4444444444444444",
		},
	}); err != nil {
		t.Fatal(err)
	}

	out, err := InspectOrchestrator(context.Background(), OrchestratorOptions{
		ProgPath:           "/usr/bin/justclash",
		CorePath:           "/usr/bin/mihomo",
		ControlSocketPath:  filepath.Join(dir, "control.sock"),
		CoreUnixSocketPath: filepath.Join(dir, "mihomo.sock"),
		OutputConfigPath:   cfgPath,
		StatePath:          statePath,
		TableName:          "justclash_tproxy",
		FindProcs: func(q process.Query) ([]process.Info, error) {
			if q.Exe == "/usr/bin/justclash" {
				return []process.Info{
					{PID: 101, Exe: "/usr/bin/justclash", Args: []string{"/usr/bin/justclash", "start"}},
					{PID: 102, Exe: "/usr/bin/justclash", Args: []string{"/usr/bin/justclash", "logs", "follow"}},
				}, nil
			}
			return []process.Info{{PID: 202, Exe: "/usr/bin/mihomo"}}, nil
		},
		TableExists: func(string) (bool, error) { return true, nil },
	})
	if err != nil {
		t.Fatalf("InspectOrchestrator failed: %v", err)
	}
	for _, want := range []string{
		"running:        yes (pid 101)",
		"running:        yes (pid 202)",
		"control.sock (absent)",
		"mihomo.sock (absent)",
		"fingerprint=abcdef123456...",
		"inet justclash_tproxy (present)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(strings.ReplaceAll(out, dir, ""), "102") {
		t.Errorf("non-orchestrator justclash process leaked into output:\n%s", out)
	}
}

func TestInspectOrchestratorWithControlStatus(t *testing.T) {
	dir := t.TempDir()
	ctrlSock := filepath.Join(dir, "control.sock")
	ln, err := net.Listen("unix", ctrlSock)
	if err != nil {
		t.Fatalf("listen unix socket: %v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"state":"running","uptime_seconds":125,"restarts":2,"active_rulesets":["telegram-ipcidr"],"last_reload_at":"2026-12-20T18:00:00Z","last_reload_error":"bad uci"}`))
	})
	var connections atomic.Int32
	srv := &http.Server{Handler: mux, ConnState: func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}}
	go func() { _ = srv.Serve(ln) }()
	defer func() {
		_ = srv.Close()
		_ = ln.Close()
	}()

	out, err := InspectOrchestrator(context.Background(), OrchestratorOptions{
		ControlSocketPath:  ctrlSock,
		CoreUnixSocketPath: filepath.Join(dir, "mihomo.sock"),
		OutputConfigPath:   filepath.Join(dir, "config.json"),
		StatePath:          filepath.Join(dir, "state.json"),
		FindProcs:          func(process.Query) ([]process.Info, error) { return nil, nil },
		TableExists:        func(string) (bool, error) { return true, nil },
	})
	if err != nil {
		t.Fatalf("InspectOrchestrator failed: %v", err)
	}
	if got := connections.Load(); got != 1 {
		t.Fatalf("expected one control connection, got %d", got)
	}
	for _, want := range []string{
		"control.sock (present, listening)",
		"state:          running",
		"uptime:         2m 5s",
		"restarts:       2",
		"(error: bad uci)",
		"rulesets:       telegram-ipcidr",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func formatTestProcAddr(ip netip.Addr, port uint16) string {
	if ip.Is4() {
		b := ip.As4()
		return fmt.Sprintf("%08X:%04X", binary.NativeEndian.Uint32(b[:]), port)
	}
	b := ip.As16()
	return fmt.Sprintf("%08X%08X%08X%08X:%04X",
		binary.NativeEndian.Uint32(b[0:4]),
		binary.NativeEndian.Uint32(b[4:8]),
		binary.NativeEndian.Uint32(b[8:12]),
		binary.NativeEndian.Uint32(b[12:16]),
		port,
	)
}

func TestInspectFull(t *testing.T) {
	dir := t.TempDir()
	procRoot := filepath.Join(dir, "proc")
	for _, sub := range []string{"101", "202", "net"} {
		if err := os.MkdirAll(filepath.Join(procRoot, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(procRoot, "uptime"), []byte("1000.50 500.00\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Start time 10050 ticks = 100.5s -> uptime 900s = 15m 0s. Include spaces and ')' in comm.
	if err := os.WriteFile(filepath.Join(procRoot, "101", "status"), []byte("Name:\tjustclash\nVmRSS:\t4096 kB\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(procRoot, "101", "stat"), []byte("101 (justclash (svc)) S 1 1 1 0 -1 0 0 0 0 0 0 0 0 0 20 0 1 0 10050 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(procRoot, "202", "status"), []byte("Name:\tmihomo\nVmRSS:\t16384 kB\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(procRoot, "202", "stat"), []byte("202 (mihomo) S 101 1 1 0 -1 0 0 0 0 0 0 0 0 0 20 0 1 0 94050 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tcpTable := strings.Join([]string{
		"  sl  local_address rem_address   st",
		"   0: " + formatTestProcAddr(netip.MustParseAddr("0.0.0.0"), 9090) + " 00000000:0000 0A",
		"   1: " + formatTestProcAddr(netip.MustParseAddr("127.0.0.1"), 7893) + " 00000000:0000 0A",
	}, "\n") + "\n"
	udpTable := strings.Join([]string{
		"  sl  local_address rem_address   st",
		"   0: " + formatTestProcAddr(netip.MustParseAddr("127.0.0.1"), 1053) + " 00000000:0000 07",
		"   1: " + formatTestProcAddr(netip.MustParseAddr("127.0.0.1"), 7893) + " 00000000:0000 07",
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(procRoot, "net", "tcp"), []byte(tcpTable), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(procRoot, "net", "udp"), []byte(udpTable), 0o644); err != nil {
		t.Fatal(err)
	}

	cfgPath := filepath.Join(dir, "config.json")
	cfgJSON := `{
		"external-controller": "127.0.0.1:9090",
		"dns": {"enable": true, "listen": "127.0.0.1:1053"},
		"listeners": [{"name": "tproxy-v4", "type": "tproxy", "listen": "127.0.0.1", "port": 7893}]
	}`
	if err := os.WriteFile(cfgPath, []byte(cfgJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	statePath := filepath.Join(dir, "state.json")
	if err := workdir.SaveState(statePath, &workdir.State{
		ConfigFingerprint: "abcdef1234567890",
		StaticIPs:         []string{"1.1.1.1"},
		IPCIDRRulesets:    []workdir.IPCIDRRuleset{{Name: "r1", URL: "https://example.com/r1.mrs"}},
	}); err != nil {
		t.Fatal(err)
	}

	dhcpPath := filepath.Join(dir, "dhcp")
	dhcpUCI := "config dnsmasq\n\toption justclash_applied '1'\n\toption justclash_applied_server '127.0.0.1#1053'\n"
	if err := os.WriteFile(dhcpPath, []byte(dhcpUCI), 0o600); err != nil {
		t.Fatal(err)
	}

	serviceCfgPath := filepath.Join(dir, "justclash")
	serviceUCI := strings.Join([]string{
		"config main 'settings'",
		"\toption ipv6_enabled '0'",
		"\toption nft_apply_changes '1'",
		"\toption dnsmasq_apply_changes '1'",
		"\tlist tproxy_input_interfaces 'br-lan'",
		"\toption nft_quic_mode 'DROP'",
		"\toption nft_dns_mode 'BY RULES'",
		"\toption nft_dot_mode 'BY RULES'",
		"\toption nft_doh_mode 'BY RULES'",
		"\toption nft_ntp_mode 'BY RULES'",
		"\toption nft_ntp_mode_router 'BY RULES'",
		"\toption mihomo_core_source_type 'github'",
		"",
		"config proxy 'proxy'",
		"\toption controller_bind_interface 'br-lan'",
		"\toption api_password 'SUPER_SECRET_PASSWORD'",
		"\toption api_tls '0'",
		"",
	}, "\n")
	if err := os.WriteFile(serviceCfgPath, []byte(serviceUCI), 0o600); err != nil {
		t.Fatal(err)
	}

	crontabPath := filepath.Join(dir, "crontab")
	crontabData := "0 5 * * 0 /etc/init.d/justclash restart # Core Autorestart\n0 1 * * * /bin/echo unrelated\n"
	if err := os.WriteFile(crontabPath, []byte(crontabData), 0o600); err != nil {
		t.Fatal(err)
	}

	var gotUnsafe bool
	opts := FullOptions{
		OrchestratorOptions: OrchestratorOptions{
			ProgPath:           "/usr/bin/justclash",
			CorePath:           "/usr/bin/mihomo",
			ControlSocketPath:  filepath.Join(dir, "control.sock"),
			CoreUnixSocketPath: filepath.Join(dir, "mihomo.sock"),
			OutputConfigPath:   cfgPath,
			StatePath:          statePath,
			TableName:          "justclash_tproxy",
			FindProcs: func(q process.Query) ([]process.Info, error) {
				if q.Exe == "/usr/bin/justclash" {
					return []process.Info{{PID: 101, Exe: "/usr/bin/justclash", Args: []string{"/usr/bin/justclash", "start"}}}, nil
				}
				return []process.Info{{PID: 202, Exe: "/usr/bin/mihomo"}}, nil
			},
			TableExists: func(string) (bool, error) { return true, nil },
		},
		ProcRoot:          procRoot,
		DHCPConfigPath:    dhcpPath,
		ServiceConfigPath: serviceCfgPath,
		CrontabPath:       crontabPath,
		Unsafe:            true,
		SystemReport: func(context.Context) string {
			return "  justclash:   0.180.0_rc1\n"
		},
		NFTablesReport: func(table string, unsafe bool) (string, error) {
			gotUnsafe = unsafe
			return "Table inet " + table + ": present\n", nil
		},
		RoutesReport: func() (string, error) {
			return "Policy routing (table 100, fwmark 0x4):\n", nil
		},
		HWIDReport: func(context.Context) (string, error) {
			return "TEST-HWID", nil
		},
	}
	out, err := InspectFull(context.Background(), opts)
	if err != nil {
		t.Fatalf("InspectFull failed: %v", err)
	}
	if !gotUnsafe {
		t.Errorf("Unsafe flag was not propagated to NFTablesReport")
	}
	for _, want := range []string{
		"=== System ===",
		"justclash:   0.180.0_rc1",
		"=== Orchestrator ===",
		"orchestrator (pid 101): rss=4.0 MiB (4096 kB), uptime=15m 0s",
		"mihomo (pid 202): rss=16.0 MiB (16384 kB), uptime=1m 0s",
		"static_ips=1, static_source_ips=0, ipcidr_rulesets=1",
		"external-controller        tcp 127.0.0.1:9090         listening",
		"dns                        tcp 127.0.0.1:1053         not listening",
		"dns                        udp 127.0.0.1:1053         listening",
		"listener:tproxy-v4         tcp 127.0.0.1:7893         listening",
		"listener:tproxy-v4         udp 127.0.0.1:7893         listening",
		"=== TProxy ===",
		"  TProxy IPv4: tcp=listening, udp=listening (127.0.0.1:7893)",
		"  TProxy IPv6: disabled",
		"dhcp.@dnsmasq[0]: applied=1 (upstream=127.0.0.1#1053)",
		"=== Config ===",
		"validation:",
		"tproxy_input_interfaces: br-lan",
		"nft_quic_mode:           DROP",
		"controller_bind_iface:   br-lan",
		"=== Schedules ===",
		"0 5 * * 0 /etc/init.d/justclash restart # Core Autorestart",
		"=== HWID ===",
		"TEST-HWID",
		"Table inet justclash_tproxy: present",
		"Policy routing (table 100, fwmark 0x4):",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "SUPER_SECRET_PASSWORD") || strings.Contains(out, "unrelated") {
		t.Errorf("secret or unrelated cron line leaked into output:\n%s", out)
	}

	opts.Unsafe = false
	gotUnsafe = true
	safeOut, err := InspectFull(context.Background(), opts)
	if err != nil {
		t.Fatalf("InspectFull safe failed: %v", err)
	}
	if gotUnsafe {
		t.Errorf("Unsafe=false was not propagated to NFTablesReport")
	}
	if strings.Contains(safeOut, "=== HWID ===") || strings.Contains(safeOut, "TEST-HWID") {
		t.Errorf("HWID leaked into safe diag full output:\n%s", safeOut)
	}
}

func TestInspectTLSCertAndMemSummary(t *testing.T) {
	dir := t.TempDir()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "router.local"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPath := filepath.Join(dir, "cert.pem")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(certPath, certPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	okOut := inspectTLSCert(certPath, time.Now())
	if !strings.Contains(okOut, ", ok)") {
		t.Errorf("expected ok cert summary, got %q", okOut)
	}
	expiredOut := inspectTLSCert(certPath, time.Now().Add(48*time.Hour))
	if !strings.Contains(expiredOut, "EXPIRED") {
		t.Errorf("expected EXPIRED cert summary, got %q", expiredOut)
	}

	memPath := filepath.Join(dir, "meminfo")
	memData := "MemTotal:       245760 kB\nMemFree:        102400 kB\nMemAvailable:   163840 kB\n"
	if err := os.WriteFile(memPath, []byte(memData), 0o644); err != nil {
		t.Fatal(err)
	}
	gotMem := readMemSummary(memPath)
	if gotMem != "160.0 MiB available / 240.0 MiB total" {
		t.Errorf("unexpected mem summary: %q", gotMem)
	}
}

func TestInspectListeningPortsAndTProxyIPv6(t *testing.T) {
	dir := t.TempDir()
	procNet := filepath.Join(dir, "proc", "net")
	if err := os.MkdirAll(procNet, 0o755); err != nil {
		t.Fatal(err)
	}
	tcpTable := "  sl  local_address rem_address   st\n   0: " + formatTestProcAddr(netip.MustParseAddr("127.0.0.1"), 7893) + " 00000000:0000 0A\n"
	udpTable := "  sl  local_address rem_address   st\n"
	tcp6Table := "  sl  local_address rem_address   st\n   0: " + formatTestProcAddr(netip.MustParseAddr("::1"), 7893) + " 00000000000000000000000000000000:0000 0A\n"
	udp6Table := "  sl  local_address rem_address   st\n   0: " + formatTestProcAddr(netip.MustParseAddr("::1"), 7893) + " 00000000000000000000000000000000:0000 07\n"
	for name, content := range map[string]string{
		"tcp":  tcpTable,
		"udp":  udpTable,
		"tcp6": tcp6Table,
		"udp6": udp6Table,
	} {
		if err := os.WriteFile(filepath.Join(procNet, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfgPath := filepath.Join(dir, "config.json")
	cfgJSON := `{
		"listeners": [
			{"name": "tproxy-v4", "type": "tproxy", "listen": "127.0.0.1", "port": 7893},
			{"name": "tproxy-v6", "type": "tproxy", "listen": "::1", "port": 7893}
		]
	}`
	if err := os.WriteFile(cfgPath, []byte(cfgJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	_, tproxyOut := inspectListeningPortsAndTProxy(cfgPath, filepath.Join(dir, "proc"))
	for _, want := range []string{
		"  TProxy IPv4: tcp=listening, udp=not listening (127.0.0.1:7893)",
		"  TProxy IPv6: tcp=listening, udp=listening ([::1]:7893)",
	} {
		if !strings.Contains(tproxyOut, want) {
			t.Errorf("tproxy output missing %q:\n%s", want, tproxyOut)
		}
	}
}
