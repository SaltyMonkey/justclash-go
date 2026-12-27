package diag

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	schedule "github.com/SaltyMonkey/justclash-go/src/app/schedule"
	sysinfo "github.com/SaltyMonkey/justclash-go/src/app/sysinfo"
	workdir "github.com/SaltyMonkey/justclash-go/src/app/workdir"
	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
	procnet "github.com/SaltyMonkey/justclash-go/src/internal/procnet"
)

const (
	// Standard Linux USER_HZ used in /proc/<pid>/stat starttime on OpenWrt targets.
	linuxClockTicksPerSec = 100
)

// FullOptions configures paths and hooks used by InspectFull.
type FullOptions struct {
	OrchestratorOptions
	ProcRoot          string
	DHCPConfigPath    string
	ServiceConfigPath string
	CrontabPath       string
	Unsafe            bool
	NFTablesReport    func(tableName string, unsafe bool) (string, error)
	RoutesReport      func() (string, error)
	HWIDReport        func(context.Context) (string, error)
	SystemReport      func(context.Context) string
	CoreVersionFunc   func(context.Context, string) string
}

func fillFullDefaults(opts FullOptions) FullOptions {
	opts.OrchestratorOptions = fillOrchestratorDefaults(opts.OrchestratorOptions)
	opts.ProcRoot = cmp.Or(opts.ProcRoot, "/proc")
	opts.ServiceConfigPath = cmp.Or(opts.ServiceConfigPath, paths.ConfigPath)
	opts.CrontabPath = cmp.Or(opts.CrontabPath, schedule.CrontabPath)
	if opts.RoutesReport == nil {
		opts.RoutesReport = InspectPolicyRouting
	}
	if opts.HWIDReport == nil {
		opts.HWIDReport = sysinfo.GenerateHWID
	}
	return opts
}

// InspectFull returns an extended diagnostic snapshot covering system metadata,
// orchestrator/Mihomo status, process metrics, socket metadata, listening ports,
// dnsmasq state, config validation & safe flags, managed cron schedules, nftables,
// and routes. When opts.Unsafe is true, HWID, nftables set elements, and terse rule
// expressions are included.
func InspectFull(ctx context.Context, opts FullOptions) (string, error) {
	opts = fillFullDefaults(opts)
	firewallOut, firewallErr := inspectFirewall(ctx, &opts)

	orchOut, orchPIDs, corePIDs := inspectOrchestratorWithPIDs(ctx, opts.OrchestratorOptions)
	needCoreVersion := len(corePIDs) == 0 || !strings.Contains(orchOut, "responsive (")

	var b strings.Builder
	b.WriteString("=== System ===\n")
	if opts.SystemReport != nil {
		sysOut := opts.SystemReport(ctx)
		b.WriteString(sysOut)
		if !strings.HasSuffix(sysOut, "\n") {
			b.WriteByte('\n')
		}
	} else {
		b.WriteString(inspectSystemInfo(ctx, opts.ProcRoot, opts.CorePath, needCoreVersion, opts.CoreVersionFunc))
	}

	b.WriteString("\n=== Orchestrator ===\n")
	b.WriteString(orchOut)

	b.WriteString("\n=== Process & Socket Details ===\n")
	b.WriteString("Process metrics:\n")
	writeProcessMetrics(&b, opts.ProcRoot, "orchestrator", orchPIDs)
	writeProcessMetrics(&b, opts.ProcRoot, "mihomo", corePIDs)

	b.WriteString("\nSocket metadata:\n")
	fmt.Fprintf(&b, "  control socket: %s (%s)\n", opts.ControlSocketPath, inspectSocketMetadata(opts.ControlSocketPath))
	fmt.Fprintf(&b, "  mihomo socket:  %s (%s)\n", opts.CoreUnixSocketPath, inspectSocketMetadata(opts.CoreUnixSocketPath))

	if st, err := workdir.LoadState(opts.StatePath); err == nil {
		fmt.Fprintf(&b, "\nState summary:\n  static_ips=%d, static_source_ips=%d, ipcidr_rulesets=%d\n",
			len(st.StaticIPs), len(st.StaticSourceIPs), len(st.IPCIDRRulesets))
	}

	portsOut, tproxyOut := inspectListeningPortsAndTProxy(opts.OutputConfigPath, opts.ProcRoot)
	b.WriteString("\n=== Listening Ports ===\n")
	b.WriteString(portsOut)
	b.WriteString("\n=== TProxy ===\n")
	b.WriteString(tproxyOut)

	writeDNSReport(&b, opts.DHCPConfigPath)

	b.WriteString("\n=== Config ===\n")
	b.WriteString(inspectConfigSummary(opts.ServiceConfigPath))

	b.WriteString("\n=== Schedules ===\n")
	b.WriteString(inspectSchedules(opts.CrontabPath))

	if opts.Unsafe {
		b.WriteString("\n=== HWID ===\n")
		if hwid, err := opts.HWIDReport(ctx); err != nil {
			fmt.Fprintf(&b, "error: %v\n", err)
		} else {
			fmt.Fprintf(&b, "%s\n", hwid)
		}
	}

	writeFirewallReport(&b, firewallOut, firewallErr)

	b.WriteString("\n=== Routes ===\n")
	routesOut, err := opts.RoutesReport()
	writeReportBody(&b, routesOut, err)

	return b.String(), nil
}

func writeReportBody(b *strings.Builder, report string, err error) {
	if err != nil {
		fmt.Fprintf(b, "error: %v\n", err)
		return
	}
	b.WriteString(report)
	if !strings.HasSuffix(report, "\n") {
		b.WriteByte('\n')
	}
}

func writeProcessMetrics(b *strings.Builder, procRoot, role string, pids []int) {
	if len(pids) == 0 {
		fmt.Fprintf(b, "  %s: (not running)\n", role)
		return
	}
	sysUptime, uptimeOK := readSystemUptime(filepath.Join(procRoot, "uptime"))
	for _, pid := range pids {
		rss := "unavailable"
		if kb, ok := readProcVmRSSKB(filepath.Join(procRoot, strconv.Itoa(pid), "status")); ok {
			rss = fmt.Sprintf("%.1f MiB (%d kB)", float64(kb)/1024, kb)
		}
		uptime := "unavailable"
		if uptimeOK {
			if startTicks, ok := readProcStartTicks(filepath.Join(procRoot, strconv.Itoa(pid), "stat")); ok {
				procSec := sysUptime - float64(startTicks)/linuxClockTicksPerSec
				if procSec < 0 {
					procSec = 0
				}
				uptime = formatDuration(time.Duration(procSec * float64(time.Second)))
			}
		}
		fmt.Fprintf(b, "  %s (pid %d): rss=%s, uptime=%s\n", role, pid, rss, uptime)
	}
}

func readProcVmRSSKB(statusPath string) (int64, bool) {
	raw, err := os.ReadFile(statusPath)
	if err != nil {
		return 0, false
	}
	for line := range bytes.Lines(raw) {
		if !bytes.HasPrefix(line, []byte("VmRSS:")) {
			continue
		}
		fields := bytes.Fields(line)
		if len(fields) < 2 {
			return 0, false
		}
		kb, err := strconv.ParseInt(string(fields[1]), 10, 64)
		if err != nil || kb < 0 {
			return 0, false
		}
		return kb, true
	}
	return 0, false
}

func readSystemUptime(path string) (float64, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return 0, false
	}
	sec, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || sec < 0 {
		return 0, false
	}
	return sec, true
}

func readProcStartTicks(statPath string) (uint64, bool) {
	raw, err := os.ReadFile(statPath)
	if err != nil {
		return 0, false
	}
	closeParen := bytes.LastIndexByte(raw, ')')
	if closeParen < 0 || closeParen+1 >= len(raw) {
		return 0, false
	}
	// Fields after ')' start at field 3 (state); field 22 (starttime) is index 19.
	fields := strings.Fields(string(raw[closeParen+1:]))
	if len(fields) <= 19 {
		return 0, false
	}
	ticks, err := strconv.ParseUint(fields[19], 10, 64)
	if err != nil {
		return 0, false
	}
	return ticks, true
}

func formatDuration(d time.Duration) string {
	totalSec := int64(d.Seconds())
	if totalSec < 0 {
		totalSec = 0
	}
	days := totalSec / 86400
	hours := (totalSec % 86400) / 3600
	mins := (totalSec % 3600) / 60
	secs := totalSec % 60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh %dm %ds", days, hours, mins, secs)
	case hours > 0:
		return fmt.Sprintf("%dh %dm %ds", hours, mins, secs)
	case mins > 0:
		return fmt.Sprintf("%dm %ds", mins, secs)
	default:
		return fmt.Sprintf("%ds", secs)
	}
}

func inspectSocketMetadata(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "absent"
		}
		return fmt.Sprintf("error: %v", err)
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Sprintf("not a socket, mode=%04o", info.Mode().Perm())
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprintf("mode=%04o, owner=%d:%d", info.Mode().Perm(), st.Uid, st.Gid)
	}
	return fmt.Sprintf("mode=%04o", info.Mode().Perm())
}

type runtimePortsConfig struct {
	ExternalController    string `json:"external-controller"`
	ExternalControllerTLS string `json:"external-controller-tls"`
	DNS                   struct {
		Enable bool   `json:"enable"`
		Listen string `json:"listen"`
	} `json:"dns"`
	Listeners []struct {
		Name   string `json:"name"`
		Type   string `json:"type"`
		Listen string `json:"listen"`
		Port   int    `json:"port"`
		UDP    bool   `json:"udp"`
	} `json:"listeners"`
}

type expectedPort struct {
	label    string
	proto    string
	addr     netip.Addr
	port     uint16
	rawEnd   string
	isTProxy bool
}

type tproxyFamilyState struct {
	configured bool
	endpoint   string
	tcpStatus  string
	udpStatus  string
}

func formatTProxyLine(label string, st tproxyFamilyState, absentLabel string) string {
	if !st.configured {
		return fmt.Sprintf("  %s: %s\n", label, absentLabel)
	}
	tcpSt := st.tcpStatus
	if tcpSt == "" {
		tcpSt = "n/a"
	}
	udpSt := st.udpStatus
	if udpSt == "" {
		udpSt = "n/a"
	}
	return fmt.Sprintf("  %s: tcp=%s, udp=%s (%s)\n", label, tcpSt, udpSt, st.endpoint)
}

func inspectListeningPortsAndTProxy(configPath, procRoot string) (string, string) {
	cfg, err := jsonutil.DecodeFile[runtimePortsConfig](configPath)
	if err != nil {
		var msg string
		if errors.Is(err, os.ErrNotExist) {
			msg = fmt.Sprintf("config %s absent\n", configPath)
		} else {
			msg = fmt.Sprintf("error reading config %s: %v\n", configPath, err)
		}
		return msg, msg
	}

	var targets []expectedPort
	addEndpoint := func(label, endpoint string, isTProxy bool, protos ...string) {
		endpoint = strings.TrimSpace(endpoint)
		if endpoint == "" {
			return
		}
		host, portStr, splitErr := net.SplitHostPort(endpoint)
		if splitErr != nil {
			return
		}
		portNum, parseErr := strconv.ParseUint(portStr, 10, 16)
		if parseErr != nil || portNum == 0 {
			return
		}
		addr := netip.IPv6Unspecified()
		if host != "" {
			if parsed, addrErr := netip.ParseAddr(host); addrErr == nil {
				addr = parsed.Unmap()
			} else {
				return
			}
		}
		for _, proto := range protos {
			targets = append(targets, expectedPort{
				label:    label,
				proto:    proto,
				addr:     addr,
				port:     uint16(portNum),
				rawEnd:   endpoint,
				isTProxy: isTProxy,
			})
		}
	}

	addEndpoint("external-controller", cfg.ExternalController, false, "tcp")
	addEndpoint("external-controller-tls", cfg.ExternalControllerTLS, false, "tcp")
	if cfg.DNS.Enable {
		addEndpoint("dns", cfg.DNS.Listen, false, "tcp", "udp")
	}
	for _, l := range cfg.Listeners {
		if l.Port < 1 || l.Port > 65535 {
			continue
		}
		host := strings.TrimSpace(l.Listen)
		if host == "" {
			host = "0.0.0.0"
		}
		endpoint := net.JoinHostPort(host, strconv.Itoa(l.Port))
		protos := []string{"tcp"}
		if l.UDP || l.Type == "tproxy" {
			protos = append(protos, "udp")
		}
		label := l.Name
		if label == "" {
			label = l.Type
		}
		addEndpoint("listener:"+label, endpoint, l.Type == "tproxy", protos...)
	}

	if len(targets) == 0 {
		return "(no ports declared in config)\n", formatTProxyLine("TProxy IPv4", tproxyFamilyState{}, "not configured") + formatTProxyLine("TProxy IPv6", tproxyFamilyState{}, "disabled")
	}

	procNetDir := filepath.Join(procRoot, "net")
	tcpSockets, tcpErr := procnet.ReadSockets(procNetDir, false, procnet.TCPStateListen, false)
	if errors.Is(tcpErr, os.ErrNotExist) {
		tcpErr = nil
	}
	udpSockets, udpErr := procnet.ReadSockets(procNetDir, true, procnet.UDPStateClose, false)
	if errors.Is(udpErr, os.ErrNotExist) {
		udpErr = nil
	}

	var b strings.Builder
	var v4, v6 tproxyFamilyState
	for _, t := range targets {
		sockets, readErr := tcpSockets, tcpErr
		if t.proto == "udp" {
			sockets, readErr = udpSockets, udpErr
		}
		status := "not listening"
		if readErr != nil {
			status = fmt.Sprintf("error: %v", readErr)
		} else if isPortListening(sockets, t.addr, t.port) {
			status = "listening"
		}
		fmt.Fprintf(&b, "  %-26s %-3s %-22s %s\n", t.label, t.proto, t.rawEnd, status)
		if t.isTProxy {
			st := &v4
			if t.addr.Is6() {
				st = &v6
			}
			st.configured = true
			if st.endpoint == "" {
				st.endpoint = t.rawEnd
			}
			if t.proto == "udp" {
				st.udpStatus = status
			} else {
				st.tcpStatus = status
			}
		}
	}
	tproxyOut := formatTProxyLine("TProxy IPv4", v4, "not configured") + formatTProxyLine("TProxy IPv6", v6, "disabled")
	return b.String(), tproxyOut
}

func isPortListening(sockets []procnet.Socket, target netip.Addr, port uint16) bool {
	target = target.Unmap()
	for _, s := range sockets {
		if s.Port != port {
			continue
		}
		if s.Addr == target {
			return true
		}
		if s.Addr.IsUnspecified() && (s.Addr.Is6() || s.Addr.Is4() == target.Is4()) {
			return true
		}
		if target.IsUnspecified() && (target.Is6() || s.Addr.Is4() == target.Is4()) {
			return true
		}
	}
	return false
}
