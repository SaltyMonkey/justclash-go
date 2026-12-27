package nftables

import (
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	rulesets "github.com/SaltyMonkey/justclash-go/src/app/network/rulesets"
)

const dnsHijackPrio = -151

type scriptWriter struct {
	w   io.Writer
	err error
}

func (s *scriptWriter) WriteString(str string) {
	if s.err != nil {
		return
	}
	if _, err := io.WriteString(s.w, str); err != nil {
		s.err = err
	}
}

func (s *scriptWriter) Printf(format string, args ...any) {
	if s.err != nil {
		return
	}
	if _, err := fmt.Fprintf(s.w, format, args...); err != nil {
		s.err = err
	}
}

// RenderTable builds the full nftables table script for cfg (without delete/replace preamble).
// It returns the rendered script and any non-fatal warnings.
func RenderTable(cfg Config) (string, []string, error) {
	prep, err := prepareInputs(cfg)
	if err != nil {
		return "", nil, err
	}
	var b strings.Builder
	if err := writePreparedTable(&b, cfg, prep); err != nil {
		return "", nil, err
	}
	return b.String(), append([]string(nil), prep.warnings...), nil
}

func renderReplaceScript(cfg Config) (string, string, []string, error) {
	prep, err := prepareInputs(cfg)
	if err != nil {
		return "", "", nil, err
	}
	var b strings.Builder
	if err := writeReplaceScript(&b, cfg, prep); err != nil {
		return "", "", nil, err
	}
	return prep.tableName, b.String(), append([]string(nil), prep.warnings...), nil
}

// Declaring the table before deleting it makes the batch safe even if it is absent.
func deleteTableScript(name string) string {
	return fmt.Sprintf("table inet %s\ndelete table inet %s\n", name, name)
}

func writeReplaceScript(w io.Writer, cfg Config, prep *preparedInputs) error {
	s := &scriptWriter{w: w}
	s.WriteString(deleteTableScript(prep.tableName))
	writeTableBody(s, cfg, prep)
	return s.err
}

func writePreparedTable(w io.Writer, cfg Config, prep *preparedInputs) error {
	s := &scriptWriter{w: w}
	writeTableBody(s, cfg, prep)
	return s.err
}

func writeTableBody(s *scriptWriter, cfg Config, prep *preparedInputs) {
	s.Printf("table inet %s {\n", prep.tableName)

	writeSets(s, cfg, prep)
	if cfg.DNSMode == "HIJACK" || cfg.ExcludedHijackDNSPort > 0 {
		writeDNSChains(s, cfg, prep)
	}
	writePreroutingChain(s, cfg, prep)
	if !cfg.IPv6Enabled && cfg.RejectForwardedIPv6 {
		writeForwardIPv6Chain(s, prep)
	}
	writeOutputChain(s, cfg, prep)

	s.WriteString("}\n")
}

func writeSets(s *scriptWriter, cfg Config, prep *preparedInputs) {
	writePrefixSet(s, "private_ips", "ipv4_addr", prep.privateIP4)
	writePrefixSet(s, "fake_ips", "ipv4_addr", prep.fakeIP4)
	writeIfNameSet(s, "inbound_interfaces", prep.inputIfaces)
	writePrefixSet(s, "ruleset_static_ips", "ipv4_addr", prep.staticIP4)
	writePrefixSet(s, "ruleset_source_ips", "ipv4_addr", prep.sourceIP4)
	if cfg.IPv6Enabled || cfg.RejectForwardedIPv6 {
		writePrefixSet(s, "private_ip6s", "ipv6_addr", prep.privateIP6)
	}
	if cfg.IPv6Enabled {
		writePrefixSet(s, "fake_ip6s", "ipv6_addr", prep.fakeIP6)
		writePrefixSet(s, "ruleset6_static_ips", "ipv6_addr", prep.staticIP6)
		writePrefixSet(s, "ruleset6_source_ips", "ipv6_addr", prep.sourceIP6)
	}
	if cfg.DoHMode == "DROP" && len(prep.dohIP4) > 0 {
		writePrefixSet(s, "doh_ips", "ipv4_addr", prep.dohIP4)
	}
	if cfg.DoHMode == "DROP" && cfg.IPv6Enabled && len(prep.dohIP6) > 0 {
		writePrefixSet(s, "doh_ip6s", "ipv6_addr", prep.dohIP6)
	}
	if cfg.ExcludedHijackDNSPort > 0 && len(prep.dnsRedirIfaces) > 0 {
		writeIfNameSet(s, "dns_redirect_interfaces", prep.dnsRedirIfaces)
	}
	// Stream each ruleset file independently so peak memory is max(single ruleset) instead of sum(all rulesets).
	for _, rs := range prep.rulesets {
		if s.err != nil {
			return
		}
		var rs4, rs6 []netip.Prefix
		if info, statErr := os.Stat(rs.filePath); statErr == nil && !info.IsDir() && info.Size() > 0 {
			v4, v6, readErr := rulesets.ReadCIDRFile(rs.filePath, cfg.IPv6Enabled)
			if readErr != nil {
				prep.warnings = append(prep.warnings, fmt.Sprintf("failed to preload %s from %s: %v", rs.safeName, rs.filePath, readErr))
			} else {
				rs4 = v4
				rs6 = v6
			}
		}
		writePrefixSet(s, "ruleset_"+rs.safeName, "ipv4_addr", rs4)
		if cfg.IPv6Enabled {
			writePrefixSet(s, "ruleset6_"+rs.safeName, "ipv6_addr", rs6)
		}
	}
}

func writePrefixSet(s *scriptWriter, name, nftType string, prefixes []netip.Prefix) {
	s.Printf("\tset %s {\n\t\ttype %s\n\t\tflags interval\n", name, nftType)
	if len(prefixes) > 0 {
		s.WriteString("\t\telements = { ")
		writePrefixes(s, prefixes)
		s.WriteString(" }\n")
	}
	s.WriteString("\t}\n\n")
}

func writeIfNameSet(s *scriptWriter, name string, ifaces []string) {
	s.Printf("\tset %s {\n\t\ttype ifname\n", name)
	if len(ifaces) > 0 {
		s.WriteString("\t\telements = { ")
		for i, iface := range ifaces {
			if i > 0 {
				s.WriteString(", ")
			}
			s.WriteString(strconv.Quote(iface))
		}
		s.WriteString(" }\n")
	}
	s.WriteString("\t}\n\n")
}

func writeDNSChains(s *scriptWriter, cfg Config, prep *preparedInputs) {
	s.Printf("\tchain dns_hijack {\n\t\ttype nat hook prerouting priority %d; policy accept;\n", dnsHijackPrio)
	s.Printf("\t\tiifname @inbound_interfaces meta l4proto { tcp, udp } th dport %d goto dns_clients\n", defaults.DNSPort)
	if cfg.ExcludedHijackDNSPort > 0 && len(prep.dnsRedirIfaces) > 0 {
		s.Printf("\t\tiifname @dns_redirect_interfaces meta l4proto { tcp, udp } th dport %d goto dns_excluded\n", defaults.DNSPort)
	}
	s.WriteString("\t}\n\n")

	s.WriteString("\tchain dns_clients {\n")
	if len(prep.excludedMACs) > 0 {
		s.Printf("\t\tether saddr %s goto dns_excluded\n", formatMACExpr(prep.excludedMACs))
	}
	if len(prep.excludedIP4) > 0 {
		s.WriteString("\t\tip saddr { ")
		writePrefixes(s, prep.excludedIP4)
		s.WriteString(" } goto dns_excluded\n")
	}
	if len(prep.excludedIP6) > 0 {
		s.WriteString("\t\tip6 saddr { ")
		writePrefixes(s, prep.excludedIP6)
		s.WriteString(" } goto dns_excluded\n")
	}
	if cfg.DNSMode == "HIJACK" {
		if !cfg.IPv6Enabled {
			s.WriteString("\t\tmeta nfproto ipv6 return\n")
		}
		s.WriteString("\t\tfib daddr type { local, broadcast, anycast, multicast } return comment \"Bypass local, broadcast, anycast, and multicast DNS destinations\"\n")
		s.WriteString("\t\tip daddr @private_ips return comment \"Bypass private/LAN DNS destinations\"\n")
		if cfg.IPv6Enabled {
			s.WriteString("\t\tip6 daddr @private_ip6s return comment \"Bypass private/LAN IPv6 DNS destinations\"\n")
		}
		s.Printf("\t\tmeta l4proto { tcp, udp } redirect to :%d comment \"Hijack external DNS to router\"\n", defaults.DNSPort)
	}
	s.WriteString("\t}\n\n")

	s.WriteString("\tchain dns_excluded {\n")
	if cfg.ExcludedHijackDNSPort > 0 {
		s.Printf("\t\tmeta l4proto { tcp, udp } redirect to :%d comment \"Send clients to the configured DNS port\"\n", cfg.ExcludedHijackDNSPort)
	}
	s.WriteString("\t}\n\n")
}

func writePreroutingChain(s *scriptWriter, cfg Config, prep *preparedInputs) {
	mark := formatHexMark(defaults.NFTableFwmarkFinal)
	s.WriteString("\tchain prerouting {\n\t\ttype filter hook prerouting priority mangle; policy accept;\n")
	if !cfg.IPv6Enabled {
		s.WriteString("\t\tmeta nfproto ipv6 return comment \"Bypass IPv6 traffic\"\n")
		s.Printf("\t\tiifname \"lo\" meta mark & %s == %s meta l4proto { tcp, udp } tproxy ip to 127.0.0.1:%d accept comment \"Accept marked router IPv4 traffic\"\n",
			mark, mark, cfg.TProxyPort)
	} else {
		s.Printf("\t\tiifname \"lo\" meta nfproto ipv4 meta mark & %s == %s meta l4proto { tcp, udp } tproxy ip to 127.0.0.1:%d accept comment \"Accept marked router IPv4 traffic\"\n",
			mark, mark, cfg.TProxyPort)
		s.Printf("\t\tiifname \"lo\" meta nfproto ipv6 meta mark & %s == %s meta l4proto { tcp, udp } tproxy ip6 to [::1]:%d accept comment \"Accept marked router IPv6 traffic\"\n",
			mark, mark, cfg.TProxyPort)
	}

	if len(prep.inputIfaces) == 1 {
		s.Printf("\t\tiifname != %s return comment \"Bypass non-intercepted interfaces\"\n", strconv.Quote(prep.inputIfaces[0]))
	} else {
		s.WriteString("\t\tiifname != @inbound_interfaces return comment \"Bypass non-intercepted interfaces\"\n")
	}
	s.WriteString("\t\tct direction reply return comment \"Bypass conntrack reply traffic\"\n")
	s.WriteString("\t\tip daddr @fake_ips icmp type echo-request reject with icmpx type admin-prohibited comment \"Reject ping to Fake-IP\"\n")
	if cfg.IPv6Enabled {
		s.WriteString("\t\tip6 daddr @fake_ip6s icmpv6 type echo-request reject with icmpx type admin-prohibited comment \"Reject ping to Fake-IP6\"\n")
	}
	s.WriteString("\t\tmeta l4proto != { tcp, udp } return comment \"Bypass non-TCP/UDP traffic\"\n")
	s.WriteString("\t\tfib daddr type { local, broadcast, anycast, multicast } return comment \"Bypass local, broadcast, anycast, and multicast traffic\"\n")
	s.WriteString("\t\tip daddr @private_ips return comment \"Bypass private/LAN IP ranges\"\n")
	if cfg.IPv6Enabled {
		s.WriteString("\t\tip6 daddr @private_ip6s return comment \"Bypass private/LAN IPv6 ranges\"\n")
		s.WriteString("\t\tudp sport { 546, 547 } udp dport { 546, 547 } return comment \"Bypass DHCPv6 traffic\"\n")
	}

	if len(prep.excludedMACs) > 0 {
		s.Printf("\t\tether saddr %s return comment \"Bypass excluded MACs\"\n", formatMACExpr(prep.excludedMACs))
	}
	if len(prep.excludedIP4) > 0 {
		s.WriteString("\t\tip saddr { ")
		writePrefixes(s, prep.excludedIP4)
		s.WriteString(" } return comment \"Bypass excluded client IPv4 addresses\"\n")
	}
	if len(prep.excludedIP6) > 0 {
		s.WriteString("\t\tip6 saddr { ")
		writePrefixes(s, prep.excludedIP6)
		s.WriteString(" } return comment \"Bypass excluded client IPv6 addresses\"\n")
	}
	if len(prep.excludedPorts) > 0 {
		portExpr := formatPortExpr(prep.excludedPorts)
		s.Printf("\t\tth dport %s return comment \"Bypass excluded destination ports\"\n", portExpr)
		s.Printf("\t\tth sport %s return comment \"Bypass excluded source ports\"\n", portExpr)
	}

	if cfg.DNSMode == "DROP" {
		s.Printf("\t\tth dport %d reject with icmpx type admin-prohibited comment \"Reject external DNS traffic\"\n", defaults.DNSPort)
	}
	if cfg.QUICMode == "DROP" {
		s.Printf("\t\tudp dport { %d, %d } reject with icmpx type port-unreachable comment \"Reject QUIC traffic\"\n", defaults.TLSPort, defaults.SecondaryTLSPort)
	}
	if cfg.DoTQUICMode == "DROP" {
		s.Printf("\t\tudp dport { %d, %d, %d } reject with icmpx type port-unreachable comment \"Reject DNS-over-QUIC traffic\"\n",
			defaults.DoTPort, defaults.SecondaryDoQPortSecond, defaults.SecondaryDoQPortThird)
	}
	if cfg.DoTMode == "DROP" {
		s.Printf("\t\ttcp dport %d reject with tcp reset comment \"Reject DNS-over-TLS traffic\"\n", defaults.DoTPort)
	}
	if cfg.DoHMode == "DROP" {
		if len(prep.dohIP4) > 0 {
			s.Printf("\t\tip daddr @doh_ips th dport %d reject with icmpx type admin-prohibited comment \"Reject DNS-over-HTTPS traffic\"\n", defaults.TLSPort)
		}
		if cfg.IPv6Enabled && len(prep.dohIP6) > 0 {
			s.Printf("\t\tip6 daddr @doh_ip6s th dport %d reject with icmpx type admin-prohibited comment \"Reject DNS-over-HTTPS IPv6 traffic\"\n", defaults.TLSPort)
		}
	}
	writeNTPRule(s, cfg.NTPMode)

	writeTProxy := func(match, setName, target, comment string) {
		s.Printf("\t\t%s @%s meta l4proto { tcp, udp } meta mark set %s tproxy %s accept comment %s\n",
			match, setName, mark, target, strconv.Quote(comment))
	}
	v4Target := fmt.Sprintf("ip to 127.0.0.1:%d", cfg.TProxyPort)
	v6Target := fmt.Sprintf("ip6 to [::1]:%d", cfg.TProxyPort)

	writeTProxy("ip saddr", "ruleset_source_ips", v4Target, "Intercept configured source IPs to TProxy")
	if cfg.IPv6Enabled {
		writeTProxy("ip6 saddr", "ruleset6_source_ips", v6Target, "Intercept configured source IPv6s to TProxy")
	}
	writeTProxy("ip daddr", "fake_ips", v4Target, "Intercept Fake-IP to TProxy")
	if cfg.IPv6Enabled {
		writeTProxy("ip6 daddr", "fake_ip6s", v6Target, "Intercept Fake-IP6 to TProxy")
	}
	writeTProxy("ip daddr", "ruleset_static_ips", v4Target, "Intercept Static IPs to TProxy")
	if cfg.IPv6Enabled {
		writeTProxy("ip6 daddr", "ruleset6_static_ips", v6Target, "Intercept Static IPv6s to TProxy")
	}
	for _, rs := range prep.rulesets {
		writeTProxy("ip daddr", "ruleset_"+rs.safeName, v4Target, "Intercept "+rs.safeName+" to TProxy")
		if cfg.IPv6Enabled {
			writeTProxy("ip6 daddr", "ruleset6_"+rs.safeName, v6Target, "Intercept "+rs.safeName+" IPv6 to TProxy")
		}
	}
	s.WriteString("\t}\n\n")
}

func writeForwardIPv6Chain(s *scriptWriter, prep *preparedInputs) {
	s.WriteString("\tchain forward_ipv6_reject {\n\t\ttype filter hook forward priority filter; policy accept;\n")
	s.WriteString("\t\tmeta nfproto != ipv6 return comment \"Only filter forwarded IPv6 traffic\"\n")
	if len(prep.inputIfaces) == 1 {
		s.Printf("\t\tiifname != %s return comment \"Bypass non-intercepted interfaces\"\n", strconv.Quote(prep.inputIfaces[0]))
	} else {
		s.WriteString("\t\tiifname != @inbound_interfaces return comment \"Bypass non-intercepted interfaces\"\n")
	}
	s.WriteString("\t\tip6 daddr @private_ip6s return comment \"Bypass private/LAN IPv6 ranges\"\n")
	if len(prep.excludedMACs) > 0 {
		s.Printf("\t\tether saddr %s return comment \"Bypass excluded MACs\"\n", formatMACExpr(prep.excludedMACs))
	}
	if len(prep.excludedIP6) > 0 {
		s.WriteString("\t\tip6 saddr { ")
		writePrefixes(s, prep.excludedIP6)
		s.WriteString(" } return comment \"Bypass excluded client IPv6 addresses\"\n")
	}
	s.WriteString("\t\treject with icmpv6 type admin-prohibited comment \"Reject forwarded IPv6 when IPv6 proxying is disabled\"\n")
	s.WriteString("\t}\n\n")
}

func writeOutputChain(s *scriptWriter, cfg Config, prep *preparedInputs) {
	finalMark := formatHexMark(defaults.NFTableFwmarkFinal)
	proxyMark := formatHexMark(defaults.NFTableFwmarkProxy)

	s.WriteString("\tchain output {\n\t\ttype route hook output priority mangle; policy accept;\n")
	if !cfg.IPv6Enabled {
		s.WriteString("\t\tmeta nfproto ipv6 return comment \"Bypass IPv6 traffic\"\n")
	}
	s.Printf("\t\tmeta mark & %s == %s return comment \"Bypass Core (Mihomo) traffic\"\n", proxyMark, proxyMark)
	s.WriteString("\t\tct direction reply return comment \"Bypass conntrack reply traffic\"\n")

	for _, m := range cfg.ProxyRoutingMarks {
		if m != 0 {
			hm := formatHexMark(m)
			s.Printf("\t\tmeta mark & %s == %s return comment \"Proxy routing_mark bypass\"\n", hm, hm)
		}
	}
	for _, m := range cfg.ProviderRoutingMarks {
		if m != 0 {
			hm := formatHexMark(m)
			s.Printf("\t\tmeta mark & %s == %s return comment \"Provider override_routing_mark bypass\"\n", hm, hm)
		}
	}

	s.WriteString("\t\tip daddr @fake_ips icmp type echo-request reject with icmpx type admin-prohibited comment \"Reject router ping to Fake-IP\"\n")
	if cfg.IPv6Enabled {
		s.WriteString("\t\tip6 daddr @fake_ip6s icmpv6 type echo-request reject with icmpx type admin-prohibited comment \"Reject router ping to Fake-IP6\"\n")
	}
	s.WriteString("\t\tmeta l4proto != { tcp, udp } return comment \"Bypass non-TCP/UDP traffic\"\n")
	s.WriteString("\t\tfib daddr type { local, broadcast, anycast, multicast } return comment \"Bypass local, broadcast, anycast, and multicast traffic\"\n")
	s.WriteString("\t\tip daddr @private_ips return comment \"Bypass private/LAN IP ranges\"\n")
	if cfg.IPv6Enabled {
		s.WriteString("\t\tip6 daddr @private_ip6s return comment \"Bypass private/LAN IPv6 ranges\"\n")
	}
	s.WriteString("\t\tudp sport { 67, 68 } udp dport { 67, 68 } return comment \"Bypass DHCP traffic\"\n")
	if cfg.IPv6Enabled {
		s.WriteString("\t\tudp sport { 546, 547 } udp dport { 546, 547 } return comment \"Bypass DHCPv6 traffic\"\n")
	}
	if len(prep.routerPorts) > 0 {
		portExpr := formatPortExpr(prep.routerPorts)
		s.Printf("\t\tth dport %s return comment \"Bypass excluded router destination ports\"\n", portExpr)
		s.Printf("\t\tth sport %s return comment \"Bypass excluded router source ports\"\n", portExpr)
	}
	for _, uid := range prep.excludedUIDs {
		s.Printf("\t\tmeta skuid %d return comment \"Bypass excluded user (skuid)\"\n", uid)
	}
	writeNTPRule(s, cfg.NTPModeRouter)

	writeMark := func(match, setName, comment string) {
		s.Printf("\t\t%s @%s meta mark set %s comment %s\n",
			match, setName, finalMark, strconv.Quote(comment))
	}
	writeMark("ip daddr", "fake_ips", "Mark router Fake-IP for interception")
	if cfg.IPv6Enabled {
		writeMark("ip6 daddr", "fake_ip6s", "Mark router Fake-IP6 for interception")
	}
	writeMark("ip daddr", "ruleset_static_ips", "Mark router Static IPs for interception")
	if cfg.IPv6Enabled {
		writeMark("ip6 daddr", "ruleset6_static_ips", "Mark router Static IPv6s for interception")
	}
	for _, rs := range prep.rulesets {
		writeMark("ip daddr", "ruleset_"+rs.safeName, "Mark router "+rs.safeName+" for interception")
		if cfg.IPv6Enabled {
			writeMark("ip6 daddr", "ruleset6_"+rs.safeName, "Mark router "+rs.safeName+" IPv6 for interception")
		}
	}
	s.WriteString("\t}\n")
}

func writeNTPRule(s *scriptWriter, mode string) {
	switch mode {
	case "DROP":
		s.Printf("\t\tudp dport %d drop comment \"Drop NTP traffic\"\n", defaults.NTPPort)
	case "DIRECT":
		s.Printf("\t\tudp dport %d return comment \"Bypass NTP traffic\"\n", defaults.NTPPort)
	}
}

func renderSetReplaceScript(tableName string, updates ...setUpdate) string {
	var b strings.Builder
	_ = writeSetReplaceScript(&b, tableName, updates...)
	return b.String()
}

func writeSetReplaceScript(w io.Writer, tableName string, updates ...setUpdate) error {
	s := &scriptWriter{w: w}
	for _, u := range updates {
		s.Printf("flush set inet %s %s\n", tableName, u.name)
		if len(u.prefixes) > 0 {
			s.Printf("add element inet %s %s { ", tableName, u.name)
			writePrefixes(s, u.prefixes)
			s.WriteString(" }\n")
		}
	}
	return s.err
}

type setUpdate struct {
	name     string
	prefixes []netip.Prefix
}

func writePrefixes(s *scriptWriter, prefixes []netip.Prefix) {
	var buf [64]byte
	for i, p := range prefixes {
		if s.err != nil {
			return
		}
		line := buf[:0]
		if i > 0 {
			line = append(line, ',', ' ')
		}
		_, s.err = s.w.Write(p.Masked().AppendTo(line))
	}
}

func formatPortExpr(ports []uint16) string {
	if len(ports) == 1 {
		return strconv.Itoa(int(ports[0]))
	}
	parts := make([]string, len(ports))
	for i, p := range ports {
		parts[i] = strconv.Itoa(int(p))
	}
	return "{ " + strings.Join(parts, ", ") + " }"
}

func formatMACExpr(macs []net.HardwareAddr) string {
	if len(macs) == 1 {
		return macs[0].String()
	}
	parts := make([]string, len(macs))
	for i, mac := range macs {
		parts[i] = mac.String()
	}
	return "{ " + strings.Join(parts, ", ") + " }"
}

func formatHexMark(mark uint32) string {
	return fmt.Sprintf("0x%08x", mark)
}
