package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

func TestListEntriesRedactsSecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "justclash")
	content := `
config proxies
    option name 'node-a'
    option enabled '1'
    option mode 'uri'
    option proxy_link_uri 'vless://SUPER-SECRET-UUID@example.com:443?pbk=SECRET'

config proxies 'objnode'
    option name 'node-b'
    option enabled '0'
    option mode 'object'
    option proxy_link_object '{"type":"ss","password":"SECRET"}'

config proxy_provider
    option name 'sub-main'
    option enabled '1'
    option subscription 'https://sub.example.com/private/path?token=SECRET'

config proxy_group 'grp1'
    option name 'main-group'
    option enabled '1'
    option group_type 'select'
    list proxies 'node-a'
    list providers 'sub-main'
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	proxies, err := ListEntries(path, EntryProxy)
	if err != nil {
		t.Fatal(err)
	}
	if len(proxies) != 2 || proxies[0].Detail != "uri (vless://)" || !proxies[0].Enabled || proxies[1].Detail != "object" || proxies[1].Enabled {
		t.Fatalf("unexpected proxies: %+v", proxies)
	}
	if strings.Contains(proxies[0].Detail, "SECRET") || strings.Contains(proxies[1].Detail, "SECRET") {
		t.Fatalf("secret leaked in proxy summary: %+v", proxies)
	}

	providers, err := ListEntries(path, EntryProvider)
	if err != nil {
		t.Fatal(err)
	}
	if len(providers) != 1 || providers[0].Detail != "https://sub.example.com" {
		t.Fatalf("unexpected providers: %+v", providers)
	}

	groups, err := ListEntries(path, EntryGroup)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].Detail != "select (proxies:1, providers:1)" || groups[0].Ref != "grp1" {
		t.Fatalf("unexpected groups: %+v", groups)
	}
}

func TestRemoveEntryTargetsAndWarnings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "justclash")
	content := `
config proxies 'first'
    option name 'node-a'
    option enabled '1'

config proxies
    option name 'node-b'
    option enabled '1'
    option dialer_proxy 'node-a'

config proxy_group 'grp1'
    option name 'main-group'
    option group_type 'select'
    list proxies 'node-b'

config block_rules 'block_rules'
    option proxy 'node-b'
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	warnings, err := RemoveEntry(path, EntryProxy, "node-b")
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 2 {
		t.Fatalf("expected 2 reference warnings, got %v", warnings)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("expected mode 0600 after RemoveEntry, got info=%v err=%v", info, err)
	}
	cfg, err := uci.ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	proxies := cfg.SectionsByType("proxies")
	if len(proxies) != 1 || proxies[0].GetOr("name", "") != "node-a" {
		t.Fatalf("unexpected remaining proxies: %+v", proxies)
	}

	if _, err := RemoveEntry(path, EntryGroup, "main-group"); err != nil {
		t.Fatal(err)
	}
	cfg, err = uci.ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.SectionsByType("proxy_group")) != 0 {
		t.Fatalf("expected proxy_group to be deleted")
	}

	if _, err := RemoveEntry(path, EntryProxy, "missing"); err == nil {
		t.Fatal("expected error for missing entry")
	}
}

func TestAddEntryDefaultsAndValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "justclash")
	base := `
config main 'settings'
    option ipv6_enabled '0'

config proxy 'proxy'
    option tproxy_port '7893'
    option dns_listen_port '7894'

config proxies
    option name 'existing'
    option enabled '1'
`
	if err := os.WriteFile(path, []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}

	ref, err := AddEntry(path, EntryProxy, EntryInput{
		Name: "node-new",
		URL:  "socks5://user:pass@127.0.0.1:1080",
	})
	if err != nil {
		t.Fatalf("AddEntry proxy failed: %v", err)
	}
	if ref != "@proxies[1]" {
		t.Fatalf("ref = %q, want @proxies[1]", ref)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("expected mode 0600 after AddEntry, got info=%v err=%v", info, err)
	}

	if _, err := AddEntry(path, EntryProvider, EntryInput{
		Name: "sub-1",
		URL:  "https://sub.example.com/list",
	}); err != nil {
		t.Fatalf("AddEntry provider failed: %v", err)
	}
	if _, err := AddEntry(path, EntryGroup, EntryInput{Name: "grp-1"}); err != nil {
		t.Fatalf("AddEntry group failed: %v", err)
	}

	cfg, err := uci.ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	proxies := cfg.SectionsByType("proxies")
	if len(proxies) != 2 {
		t.Fatalf("expected 2 proxies, got %d", len(proxies))
	}
	np := &proxies[1]
	for key, want := range map[string]string{
		"enabled":              "1",
		"mode":                 "uri",
		"ip_version":           "dual",
		"list_update_interval": "172800",
		"size_limit":           "10485760",
		"name":                 "node-new",
		"proxy_link_uri":       "socks5://user:pass@127.0.0.1:1080",
	} {
		if got := np.GetOr(key, ""); got != want {
			t.Errorf("proxy.%s = %q, want %q", key, got, want)
		}
	}

	provs := cfg.SectionsByType("proxy_provider")
	if len(provs) != 1 {
		t.Fatalf("expected 1 provider, got %d", len(provs))
	}
	for key, want := range map[string]string{
		"proxy":                        "DIRECT",
		"update_interval":              "3600",
		"header_hwid":                  "real",
		"header_user_agent":            "__mihomo__",
		"health_check_interval":        "360",
		"health_check_expected_status": "200/204",
		"subscription":                 "https://sub.example.com/list",
	} {
		if got := (&provs[0]).GetOr(key, ""); got != want {
			t.Errorf("provider.%s = %q, want %q", key, got, want)
		}
	}

	grps := cfg.SectionsByType("proxy_group")
	if len(grps) != 1 {
		t.Fatalf("expected 1 group, got %d", len(grps))
	}
	for key, want := range map[string]string{
		"group_type":       "select",
		"max_failed_times": "5",
		"check_interval":   "180",
		"check_timeout":    "5000",
		"lazy":             "1",
	} {
		if got := (&grps[0]).GetOr(key, ""); got != want {
			t.Errorf("group.%s = %q, want %q", key, got, want)
		}
	}

	// Invalid URI, duplicate name, reserved name, and group --url must leave file untouched.
	beforeRaw, _ := os.ReadFile(path)
	for _, tc := range []struct {
		kind  EntryKind
		input EntryInput
	}{
		{EntryProxy, EntryInput{Name: "bad-uri", URL: "wireguard://example.com"}},
		{EntryProxy, EntryInput{Name: "existing", URL: "direct://"}},
		{EntryGroup, EntryInput{Name: "GLOBAL"}},
		{EntryGroup, EntryInput{Name: "bad-grp", URL: "https://example.com"}},
	} {
		if _, err := AddEntry(path, tc.kind, tc.input); err == nil {
			t.Fatalf("expected error for %s %+v", tc.kind, tc.input)
		}
	}
	afterRaw, _ := os.ReadFile(path)
	if string(afterRaw) != string(beforeRaw) {
		t.Fatalf("config file changed after rejected AddEntry calls")
	}
}

func TestSetEntryEnabled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "justclash")
	content := "config main 'settings'\n\toption ipv6_enabled '0'\n\nconfig main 'proxy'\n\toption api_password 'secretpass'\n\nconfig proxies\n\toption name 'eu1'\n\toption enabled '1'\n\toption proxy_link_uri 'direct://'\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := SetEntryEnabled(path, EntryProxy, "eu1", false); err != nil {
		t.Fatalf("SetEntryEnabled disable failed: %v", err)
	}
	cfg, err := uci.ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := (&cfg.SectionsByType("proxies")[0]).GetOr("enabled", ""); got != "0" {
		t.Fatalf("enabled = %q, want 0", got)
	}

	// Re-setting same value must be a no-op (preserve mtime).
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	if err := SetEntryEnabled(path, EntryProxy, "eu1", false); err != nil {
		t.Fatalf("no-op SetEntryEnabled failed: %v", err)
	}
	if info, err := os.Stat(path); err != nil || !info.ModTime().Equal(past) {
		t.Fatalf("expected no-op SetEntryEnabled to preserve mtime, got %v (err=%v)", info, err)
	}

	if err := SetEntryEnabled(path, EntryProxy, "missing", true); err == nil {
		t.Fatal("expected error for missing entry")
	}
}

func TestInboundEntriesCRUD(t *testing.T) {
	path := filepath.Join(t.TempDir(), "justclash")
	content := "config main 'settings'\n\toption ipv6_enabled '0'\n\nconfig main 'proxy'\n\toption api_password 'secretpass'\n\nconfig inbound\n\toption name 'existing-in'\n\toption enabled '1'\n\toption type 'socks'\n\toption port '7895'\n\toption exit_rule 'DIRECT'\n\tlist authentication 'user:secret'\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	summaries, err := ListEntries(path, EntryInbound)
	if err != nil || len(summaries) != 1 {
		t.Fatalf("ListEntries inbound = (%+v, %v)", summaries, err)
	}
	if summaries[0].Detail != "socks :7895 -> DIRECT (auth:1)" {
		t.Fatalf("unexpected inbound detail %q", summaries[0].Detail)
	}
	if strings.Contains(summaries[0].Detail, "secret") {
		t.Fatalf("inbound password leaked in summary: %q", summaries[0].Detail)
	}

	if _, err := AddEntry(path, EntryInbound, EntryInput{
		Name:           "lan-http",
		Type:           "http",
		Port:           8088,
		ExitRule:       "BY RULES",
		Authentication: []string{"alice:pw1", "bob:pw2"},
	}); err != nil {
		t.Fatalf("AddEntry inbound failed: %v", err)
	}
	cfg, err := uci.ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	inbounds := cfg.SectionsByType("inbound")
	if len(inbounds) != 2 {
		t.Fatalf("expected 2 inbounds, got %d", len(inbounds))
	}
	added := &inbounds[1]
	if added.GetOr("type", "") != "http" || added.GetOr("port", "") != "8088" || added.GetOr("exit_rule", "") != "BY RULES" || added.GetOr("name", "") != "lan-http" {
		t.Fatalf("unexpected added inbound options: %+v", added.Options)
	}
	if !slices.Equal(added.GetList("authentication"), []string{"alice:pw1", "bob:pw2"}) {
		t.Fatalf("unexpected inbound auth list: %v", added.GetList("authentication"))
	}

	// Reject missing port, invalid type, invalid port, invalid auth, and --url without modifying file.
	beforeRaw, _ := os.ReadFile(path)
	for _, bad := range []EntryInput{
		{Name: "missing-port"},
		{Name: "bad-type", Port: 7896, Type: "ftp"},
		{Name: "bad-port", Port: 70000},
		{Name: "bad-auth", Port: 7896, Authentication: []string{"no-colon"}},
		{Name: "bad-url", Port: 7896, URL: "direct://"},
	} {
		if _, err := AddEntry(path, EntryInbound, bad); err == nil {
			t.Fatalf("expected validation error for inbound %+v", bad)
		}
	}
	afterRaw, _ := os.ReadFile(path)
	if string(afterRaw) != string(beforeRaw) {
		t.Fatalf("config file changed after invalid inbound AddEntry calls")
	}
}

func TestProxyJSONAndUpdateAndShowEntry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "justclash")
	base := `
config main 'settings'
    option ipv6_enabled '0'

config proxy 'proxy'
    option tproxy_port '7893'
    option dns_listen_port '7894'
`
	if err := os.WriteFile(path, []byte(base), 0o600); err != nil {
		t.Fatal(err)
	}

	str := func(s string) *string { return &s }
	port := func(p int) *int { return &p }

	// Add URI proxy with optional routing fields.
	if _, err := AddEntry(path, EntryProxy, EntryInput{
		Name:          "wan-a",
		URL:           "direct://",
		InterfaceName: "eth1",
		RoutingMark:   "0x1000000",
		IPVersion:     "ipv4",
	}); err != nil {
		t.Fatalf("AddEntry URI proxy failed: %v", err)
	}

	// Add object-mode proxy via JSON.
	if _, err := AddEntry(path, EntryProxy, EntryInput{
		Name: "ss-obj",
		JSON: `{"type":"ss","server":"1.2.3.4","port":8388,"cipher":"aes-256-gcm","password":"SECRET"}`,
	}); err != nil {
		t.Fatalf("AddEntry JSON proxy failed: %v", err)
	}

	// Reject combining --url and --json or URI flags with --json.
	if _, err := AddEntry(path, EntryProxy, EntryInput{Name: "bad1", URL: "direct://", JSON: `{"type":"direct"}`}); err == nil {
		t.Fatal("expected error when both URL and JSON are set")
	}
	if _, err := AddEntry(path, EntryProxy, EntryInput{Name: "bad2", JSON: `{"type":"direct"}`, InterfaceName: "eth1"}); err == nil {
		t.Fatal("expected error when URI flags are combined with JSON")
	}

	// Clear routing_mark on URI proxy via empty string pointer.
	if err := UpdateEntry(path, EntryProxy, "wan-a", EntryPatch{
		RoutingMark: str(""),
		DialerProxy: str("ss-obj"),
	}); err != nil {
		t.Fatalf("UpdateEntry proxy failed: %v", err)
	}
	detail, err := ShowEntry(path, EntryProxy, "wan-a")
	if err != nil {
		t.Fatalf("ShowEntry proxy failed: %v", err)
	}
	if detail.Name != "wan-a" || !detail.Enabled {
		t.Fatalf("unexpected proxy detail header: %+v", detail)
	}
	for _, kv := range detail.Fields {
		if kv.Key == "routing_mark" {
			t.Fatalf("expected routing_mark to be cleared, got %+v", detail.Fields)
		}
	}

	// Object-mode show must redact secrets.
	objDetail, err := ShowEntry(path, EntryProxy, "ss-obj")
	if err != nil {
		t.Fatal(err)
	}
	for _, kv := range objDetail.Fields {
		if strings.Contains(kv.Value, "SECRET") {
			t.Fatalf("secret leaked in ShowEntry: %+v", objDetail.Fields)
		}
	}
	// Reject URI override on object-mode proxy.
	if err := UpdateEntry(path, EntryProxy, "ss-obj", EntryPatch{InterfaceName: str("eth1")}); err == nil {
		t.Fatal("expected error updating URI flag on object-mode proxy")
	}

	// Group add + member delta update.
	if _, err := AddEntry(path, EntryGroup, EntryInput{
		Name:      "main",
		GroupType: "fallback",
		Proxies:   []string{"wan-a", "wan-a"},
	}); err != nil {
		t.Fatalf("AddEntry group failed: %v", err)
	}
	if err := UpdateEntry(path, EntryGroup, "main", EntryPatch{
		GroupType:     str("select"),
		AddProxies:    []string{"ss-obj"},
		RemoveProxies: []string{"wan-a"},
	}); err != nil {
		t.Fatalf("UpdateEntry group failed: %v", err)
	}
	grpDetail, err := ShowEntry(path, EntryGroup, "main")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(grpDetail.Proxies, []string{"ss-obj"}) {
		t.Fatalf("group proxies = %v, want [ss-obj]", grpDetail.Proxies)
	}

	// Inbound update + clear-auth.
	if _, err := AddEntry(path, EntryInbound, EntryInput{
		Name:           "in1",
		Port:           7890,
		Authentication: []string{"u1:p1"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := UpdateEntry(path, EntryInbound, "in1", EntryPatch{
		Port:     port(7990),
		ExitRule: str("main"),
		AddAuth:  []string{"u2:p2"},
	}); err != nil {
		t.Fatalf("UpdateEntry inbound failed: %v", err)
	}
	if err := UpdateEntry(path, EntryInbound, "in1", EntryPatch{
		ClearAuth: true,
		AddAuth:   []string{"u3:p3"},
	}); err == nil {
		t.Fatal("expected error combining ClearAuth with AddAuth")
	}
	if err := UpdateEntry(path, EntryInbound, "in1", EntryPatch{ClearAuth: true}); err != nil {
		t.Fatalf("UpdateEntry inbound ClearAuth failed: %v", err)
	}
	inDetail, err := ShowEntry(path, EntryInbound, "in1")
	if err != nil {
		t.Fatal(err)
	}
	for _, kv := range inDetail.Fields {
		if strings.Contains(kv.Value, "p1") || strings.Contains(kv.Value, "p2") {
			t.Fatalf("inbound secret leaked in ShowEntry: %+v", inDetail.Fields)
		}
		if kv.Key == "port" && kv.Value != "7990" {
			t.Fatalf("inbound port = %q, want 7990", kv.Value)
		}
		if kv.Key == "auth_users" && kv.Value != "0" {
			t.Fatalf("inbound auth_users = %q, want 0", kv.Value)
		}
	}
}

func TestReorderEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "justclash")
	content := `
config main 'settings'
    option ipv6_enabled '0'

config proxy 'proxy'
    option tproxy_port '7893'
    option dns_listen_port '7894'

config proxies
    option name 'first'
    option enabled '1'
    option proxy_link_uri 'direct://'

config proxy_group
    option name 'grp-a'
    option enabled '1'
    option group_type 'select'

config proxies
    option name 'second'
    option enabled '1'
    option proxy_link_uri 'direct://'

config proxies
    option name 'third'
    option enabled '1'
    option proxy_link_uri 'direct://'

config proxy_group
    option name 'grp-b'
    option enabled '1'
    option group_type 'select'
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	// Reorder proxies by 1-based IDs; groups must keep their own slots/order.
	if err := ReorderEntries(path, EntryProxy, []int{3, 1, 2}, nil); err != nil {
		t.Fatalf("ReorderEntries by ids failed: %v", err)
	}
	proxies, err := ListEntries(path, EntryProxy)
	if err != nil {
		t.Fatal(err)
	}
	if got := []string{proxies[0].Name, proxies[1].Name, proxies[2].Name}; !slices.Equal(got, []string{"third", "first", "second"}) {
		t.Fatalf("proxies after reorder by ids = %v, want [third first second]", got)
	}

	// Reorder groups by names.
	if err := ReorderEntries(path, EntryGroup, nil, []string{"grp-b", "grp-a"}); err != nil {
		t.Fatalf("ReorderEntries by names failed: %v", err)
	}
	groups, err := ListEntries(path, EntryGroup)
	if err != nil {
		t.Fatal(err)
	}
	if got := []string{groups[0].Name, groups[1].Name}; !slices.Equal(got, []string{"grp-b", "grp-a"}) {
		t.Fatalf("groups after reorder by names = %v, want [grp-b grp-a]", got)
	}

	// Verify rejected inputs do not modify file.
	beforeRaw, _ := os.ReadFile(path)
	for _, tc := range []struct {
		kind  EntryKind
		ids   []int
		names []string
	}{
		{EntryInbound, []int{1}, nil},
		{EntryProxy, nil, nil},
		{EntryProxy, []int{1, 2, 3}, []string{"first", "second", "third"}},
		{EntryProxy, []int{1, 2}, nil},
		{EntryProxy, []int{1, 1, 2}, nil},
		{EntryProxy, []int{1, 2, 4}, nil},
		{EntryProxy, nil, []string{"first", "second", "missing"}},
		{EntryProxy, nil, []string{"first", "first", "second"}},
	} {
		if err := ReorderEntries(path, tc.kind, tc.ids, tc.names); err == nil {
			t.Fatalf("expected error for %+v", tc)
		}
	}
	afterRaw, _ := os.ReadFile(path)
	if string(afterRaw) != string(beforeRaw) {
		t.Fatal("config file changed after rejected ReorderEntries calls")
	}
}
