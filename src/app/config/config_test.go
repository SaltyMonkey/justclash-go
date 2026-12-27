package config

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

func TestResetAndEnsureCredentials(t *testing.T) {
	dir := t.TempDir()
	defaultPath := filepath.Join("..", "..", "..", "justclash", "files", "etc", "justclash", "default.config")
	activePath := filepath.Join(dir, "justclash")
	backupPath := filepath.Join(dir, "justclash.bak")

	if err := os.WriteFile(activePath, []byte("old-config"), 0o644); err != nil {
		t.Fatal(err)
	}

	backedUp, err := Reset(defaultPath, activePath, backupPath)
	if err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	if !backedUp {
		t.Fatal("expected backedUp=true")
	}

	bak, err := os.ReadFile(backupPath)
	if err != nil || string(bak) != "old-config" {
		t.Fatalf("unexpected backup content: %q (err=%v)", bak, err)
	}

	got, err := os.ReadFile(activePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), apiPasswordPlaceholder) {
		t.Fatal("placeholder was not replaced after Reset")
	}

	parsed, err := uci.Parse(got)
	if err != nil {
		t.Fatalf("reset config failed to parse: %v", err)
	}
	proxy, ok := parsed.Section("proxy")
	if !ok {
		t.Fatal("missing proxy section")
	}
	pw := proxy.GetOr("api_password", "")
	if len(pw) != 32 {
		t.Fatalf("expected 32-char base64 api_password, got %d (%q)", len(pw), pw)
	}

	// EnsureCredentials on already-initialized file is a no-op.
	if err := EnsureCredentials(activePath); err != nil {
		t.Fatalf("EnsureCredentials(no-op) failed: %v", err)
	}
}

func TestRedactServiceConfig(t *testing.T) {
	const input = `config proxy 'proxy'
    option api_password 'super-secret'
    option api_tls_key '/etc/justclash/api-key.pem'
    option core_ntp_server '194.190.168.1'
    option header_user_agent '__mihomo__'
    list nameserver 'https://dns.google/dns-query'
    option subscription 'https://example.com/sub?token=abc'
    option tproxy_port '7893'
`
	got := RedactServiceConfig(input)
	if strings.Contains(got, "super-secret") || strings.Contains(got, "example.com/sub") {
		t.Fatalf("secrets were not redacted:\n%s", got)
	}
	for _, kept := range []string{
		"option api_tls_key '/etc/justclash/api-key.pem'",
		"option core_ntp_server '194.190.168.1'",
		"option header_user_agent '__mihomo__'",
		"list nameserver 'https://dns.google/dns-query'",
		"option tproxy_port '7893'",
	} {
		if !strings.Contains(got, kept) {
			t.Errorf("expected line to remain unredacted: %q\nfull output:\n%s", kept, got)
		}
	}
}

func TestValidatePackagedConfigs(t *testing.T) {
	base := filepath.Join("..", "..", "..", "justclash", "files", "etc")
	for _, path := range []string{
		filepath.Join(base, "config", "justclash"),
		filepath.Join(base, "justclash", "default.config"),
	} {
		errs, err := ValidateFile(path)
		if err != nil {
			t.Fatalf("ValidateFile(%s) error: %v", path, err)
		}
		if len(errs) > 0 {
			t.Fatalf("ValidateFile(%s) returned unexpected errors: %v", path, errs)
		}
	}
}

func TestValidateRejectsBadOptionsAndReservedMarks(t *testing.T) {
	if err := ValidateRoutingMarkBits("0x4"); err == nil {
		t.Fatal("expected 0x4 to be rejected")
	}
	if err := ValidateRoutingMarkBits("128"); err == nil {
		t.Fatal("expected 0x80 (128) to be rejected")
	}
	if err := ValidateRoutingMarkBits("0x1000000"); err != nil {
		t.Fatalf("expected valid mark to pass: %v", err)
	}

	const bad = `
config main 'settings'
    option ipv6_enabled '2'
    option pbr_priority '99999'
    option mihomo_rulesets_files_download_url 'http://insecure.example'
    list nft_mac_exclude 'not-a-mac'

config proxy 'proxy'
    option tproxy_port '0'
    option fake_ip_range '2001:db8::/32'

config proxies
    option name 'bad node'
    option mode 'object'
    option proxy_link_object '{"type":"direct","routing-mark":132}'
`
	cfg, err := uci.ParseString(bad)
	if err != nil {
		t.Fatal(err)
	}
	errs := Validate(cfg)
	if len(errs) < 6 {
		t.Fatalf("expected at least 6 validation errors, got %d: %v", len(errs), errs)
	}
}

func TestValidateAdditionalGaps(t *testing.T) {
	const input = `
config main 'settings'
    option wait_for_wan '2'
    option mihomo_github_channel 'nightly'
    option mihomo_core_source_type 'custom'
    option tproxy_input_interfaces 'br-lan wg0'

config proxy 'proxy'
    option dashboard_repo 'unknown'
    option log_level 'verbose'
    list hosts 'bad-host-entry'
    list sniffer_skip_src_address 'not-ip'

config inbound
    option name 'in1'
    list authentication 'useronly'

config inbound
    option name 'in1'

config proxies
    option name 'dup'
    option mode 'object'
    option proxy_link_object '{invalid json'

config proxy_group
    option name 'dup'
    option group_type 'select'
`
	cfg, err := uci.ParseString(input)
	if err != nil {
		t.Fatal(err)
	}
	errs := Validate(cfg)
	joined := strings.Join(errs, "\n")
	for _, want := range []string{
		"wait_for_wan",
		"mihomo_github_channel",
		"mihomo_custom_core_url",
		"dashboard_repo",
		"log_level",
		"hosts",
		"sniffer_skip_src_address",
		"authentication",
		"proxy_link_object",
		`duplicate name "in1"`,
		`duplicate name "dup"`,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected validation error containing %q, got:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "tproxy_input_interfaces") {
		t.Errorf("expected space-separated tproxy_input_interfaces to be accepted, got:\n%s", joined)
	}
}

func TestRedactMihomoConfig(t *testing.T) {
	raw := []byte(`{
		"secret": "API-SECRET",
		"ntp": {"enable": true, "server": "194.190.168.1"},
		"listeners": [{"name": "in1", "type": "mixed", "authentication": ["alice:secretpass"]}],
		"proxies": [{
			"name": "node1",
			"type": "vless",
			"server": "vpn.example.com",
			"port": 443,
			"uuid": "SECRET-UUID",
			"servername": "sni.example.com",
			"reality-opts": {"public-key": "PUBKEY", "short-id": "SHORTID"},
			"ech-opts": {"enable": true, "config": "ECHCFG"}
		}],
		"proxy-providers": {
			"sub1": {
				"url": "https://sub.example.com/sub?token=SUBTOKEN",
				"header": {"Authorization": ["Bearer TOK"], "x-hwid": ["HWIDVAL"]},
				"health-check": {"url": "https://www.gstatic.com/generate_204"}
			}
		}
	}`)

	out, err := RedactMihomoConfig(raw)
	if err != nil {
		t.Fatalf("RedactMihomoConfig failed: %v", err)
	}
	text := string(out)
	for _, secret := range []string{
		"API-SECRET", "SECRET-UUID", "vpn.example.com", "sni.example.com",
		"PUBKEY", "SHORTID", "ECHCFG", "alice:secretpass", "SUBTOKEN", "Bearer TOK", "HWIDVAL",
	} {
		if strings.Contains(text, secret) {
			t.Errorf("secret %q leaked in redacted config:\n%s", secret, text)
		}
	}
	for _, kept := range []string{
		`"194.190.168.1"`,
		`"port": 443`,
		`"name": "node1"`,
		`"https://www.gstatic.com/generate_204"`,
	} {
		if !strings.Contains(text, kept) {
			t.Errorf("expected non-secret %s to be preserved:\n%s", kept, text)
		}
	}
	if _, err := RedactMihomoConfig([]byte(`{broken`)); err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestValidationSectionSelection(t *testing.T) {
	cfg := &uci.Config{Sections: []uci.Section{
		{Type: "inbound", Name: "settings", Anonymous: true},
		{Type: "main", Name: "settings"},
		{Type: "proxy", Name: "proxy"},
		{Type: "proxies", Name: "block_rules"},
		{Type: "inbound", Name: "direct_rules"},
		{Type: "main", Name: "settings"},
		{Type: "proxy_group", Anonymous: true},
		{Type: "proxy_provider", Name: "source"},
	}}
	s := collectValidationSections(cfg)
	if s.settings != &cfg.Sections[1] || s.proxy != &cfg.Sections[2] ||
		s.blockRules != &cfg.Sections[3] || s.directRules != &cfg.Sections[4] {
		t.Fatal("expected the first non-anonymous match for each section name")
	}
	if !slices.Equal(s.inbounds, []*uci.Section{&cfg.Sections[0], &cfg.Sections[4]}) ||
		!slices.Equal(s.proxies, []*uci.Section{&cfg.Sections[3]}) ||
		!slices.Equal(s.groups, []*uci.Section{&cfg.Sections[6]}) ||
		!slices.Equal(s.providers, []*uci.Section{&cfg.Sections[7]}) {
		t.Fatal("expected all sections of each type in source order")
	}
}

func TestValidateMixedSectionErrorOrder(t *testing.T) {
	cfg, err := uci.ParseString(`
config main 'settings'
config proxy 'proxy'
config proxy_group
    option name 'shared'
config inbound 'first'
    option name 'listener'
    option port '12345'
config proxy_provider
    option name 'source'
config proxies
    option name 'shared'
config proxy_provider 'second'
    option name 'source'
config inbound
    option name 'listener'
    option port '12345'
config proxy_group
    option name 'direct'
`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`duplicate name "listener" in inbound sections`,
		`duplicate name "source" in proxy_provider sections`,
		`duplicate name "shared" in proxies/proxy_group sections`,
		`reserved Mihomo name "direct" is not allowed in proxies/proxy_group sections`,
		`port collision: inbound "listener" conflicts with inbound "listener" on port 12345`,
	}
	if got := Validate(cfg); !slices.Equal(got, want) {
		t.Fatalf("validation errors = %q, want %q", got, want)
	}
}

func BenchmarkValidateSections(b *testing.B) {
	cfg := &uci.Config{Sections: []uci.Section{
		{Type: "main", Name: "settings"},
		{Type: "proxy", Name: "proxy"},
	}}
	for i := range 250 {
		for _, kind := range []string{"proxy_provider", "inbound", "proxies", "proxy_group"} {
			cfg.Sections = append(cfg.Sections, uci.Section{
				Type:      kind,
				Anonymous: true,
				Options: map[string]string{
					"name": kind + strconv.Itoa(i),
					"port": strconv.Itoa(12000 + i),
				},
			})
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		if errs := Validate(cfg); len(errs) != 0 {
			b.Fatalf("unexpected validation errors: %v", errs)
		}
	}
}

func TestValidateInboundPortCollisions(t *testing.T) {
	const input = `
config main 'settings'
    option nft_apply_changes '1'

config proxy 'proxy'
    option dns_listen_port '7894'
    option tproxy_port '7893'

config inbound
    option enabled '1'
    option name 'in-dup-a'
    option port '9999'

config inbound
    option enabled '1'
    option name 'in-dup-b'
    option port '9999'

config inbound
    option enabled '1'
    option name 'in-dns'
    option port '7894'

config inbound
    option enabled '1'
    option name 'in-tproxy'
    option port '7893'

config inbound
    option enabled '1'
    option name 'in-ctrl'
    option port '9090'

config inbound
    option enabled '0'
    option name 'in-disabled'
    option port '9090'
`
	cfg, err := uci.ParseString(input)
	if err != nil {
		t.Fatal(err)
	}
	errs := Validate(cfg)
	joined := strings.Join(errs, "\n")
	for _, want := range []string{
		`port collision: inbound "in-dup-b" conflicts with inbound "in-dup-a" on port 9999`,
		`port collision: inbound "in-dns" conflicts with proxy.dns_listen_port on port 7894`,
		`port collision: inbound "in-tproxy" conflicts with proxy.tproxy_port on port 7893`,
		`port collision: inbound "in-ctrl" conflicts with external-controller on port 9090`,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected error containing %q, got:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "in-disabled") {
		t.Errorf("disabled inbound must not trigger port collision:\n%s", joined)
	}
}

func TestValidateRejectsReservedOutboundNames(t *testing.T) {
	const input = `
config main 'settings'
    option ipv6_enabled '0'

config proxy 'proxy'
    option tproxy_port '7893'

config proxies
    option name 'DIRECT'
    option mode 'uri'

config proxies
    option name 'reject-drop'
    option mode 'uri'

config proxies
    option name 'PASS'
    option mode 'uri'

config proxies
    option name 'eu-direct'
    option mode 'uri'

config proxy_group
    option name 'GLOBAL'
    option group_type 'select'

config proxy_group
    option name 'Compatible'
    option group_type 'select'

config proxy_group
    option name 'REJECT'
    option group_type 'select'

config proxy_group
    option name 'PASS-RULE'
    option group_type 'select'
`
	cfg, err := uci.ParseString(input)
	if err != nil {
		t.Fatal(err)
	}
	errs := Validate(cfg)
	for _, name := range []string{"DIRECT", "reject-drop", "PASS", "GLOBAL", "Compatible", "REJECT", "PASS-RULE"} {
		want := `reserved Mihomo name "` + name + `"`
		found := false
		for _, msg := range errs {
			if strings.Contains(msg, want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected reserved name error for %q, got: %v", name, errs)
		}
	}
	for _, msg := range errs {
		if strings.Contains(msg, "eu-direct") {
			t.Errorf("valid name eu-direct should not be rejected: %v", errs)
		}
	}
}

func TestValidateBackupAndIPv6RejectOptions(t *testing.T) {
	const bad = `
config main 'settings'
    option nft_ipv6_reject_forwarded 'maybe'
    option config_autobackup '2'
    option config_cron_backup_string '*/6 * * * *'
    option config_backup_dir '../tmp'
    option config_backup_keep '101'

config proxy 'proxy'
    option tproxy_port '7893'
`
	cfg, err := uci.ParseString(bad)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(Validate(cfg), "\n")
	for _, want := range []string{
		"main.nft_ipv6_reject_forwarded",
		"main.config_autobackup",
		"main.config_cron_backup_string",
		"main.config_backup_dir",
		"main.config_backup_keep",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected validation error containing %q, got:\n%s", want, joined)
		}
	}

	const good = `
config main 'settings'
    option nft_ipv6_reject_forwarded '1'
    option config_autobackup '1'
    option config_cron_backup_string '0 3 * * 0'
    option config_backup_dir '/root/jc-backups'
    option config_backup_keep '5'

config proxy 'proxy'
    option tproxy_port '7893'
`
	goodCfg, err := uci.ParseString(good)
	if err != nil {
		t.Fatal(err)
	}
	if errs := Validate(goodCfg); len(errs) != 0 {
		t.Fatalf("expected valid config, got errors: %v", errs)
	}
}
