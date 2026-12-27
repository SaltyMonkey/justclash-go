package uci

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParseBasicAndEdgeCases(t *testing.T) {
	const input = `
package demo

# Full line comment
config main 'settings'
    option enabled '1'
    option empty ''
    option label "hello \"world\"\nline2" # inline comment
    option apostrophe 'foo'\''bar'
    option multi 'line1
line2'
    list tags 'alpha'
    list tags beta
    option override_list 'single'
    list promoted 'first'
    list promoted 'second'

config item
    option name 'anon-1'
`

	cfg, err := ParseString(input)
	if err != nil {
		t.Fatalf("ParseString failed: %v", err)
	}
	if cfg.Package != "demo" {
		t.Fatalf("Package = %q, want demo", cfg.Package)
	}
	if len(cfg.Sections) != 2 {
		t.Fatalf("len(Sections) = %d, want 2", len(cfg.Sections))
	}

	settings, ok := cfg.Section("settings")
	if !ok {
		t.Fatal("settings section not found")
	}
	if enabled, err := settings.GetBool("enabled"); err != nil || !enabled {
		t.Fatalf("GetBool(enabled) = %v, %v", enabled, err)
	}
	if empty, ok := settings.Get("empty"); !ok || empty != "" {
		t.Fatalf("Get(empty) = %q, %v", empty, ok)
	}
	if got := settings.GetOr("label", ""); got != "hello \"world\"\nline2" {
		t.Fatalf("label = %q", got)
	}
	if got := settings.GetOr("apostrophe", ""); got != "foo'bar" {
		t.Fatalf("apostrophe = %q", got)
	}
	if got := settings.GetOr("multi", ""); got != "line1\nline2" {
		t.Fatalf("multi = %q", got)
	}
	if !slices.Equal(settings.GetList("tags"), []string{"alpha", "beta"}) {
		t.Fatalf("tags = %v", settings.GetList("tags"))
	}
	if got := settings.GetOr("override_list", ""); got != "single" {
		t.Fatalf("override_list = %q", got)
	}
	if !slices.Equal(settings.GetList("promoted"), []string{"first", "second"}) {
		t.Fatalf("promoted = %v", settings.GetList("promoted"))
	}

	items := cfg.SectionsByType("item")
	if len(items) != 1 || !items[0].Anonymous || items[0].Name != anonymousSectionName(2, "item") {
		t.Fatalf("unexpected anonymous section: %+v", items)
	}
}

func TestParseNamedAndAnonymousOrder(t *testing.T) {
	name := anonymousSectionName(1, "sample")
	cfg, err := ParseString(fmt.Sprintf(`
config sample
    option value 'anonymous'
config original '%[1]s'
    list items 'first'
config sample
config updated '%[1]s'
    list items 'second'
config sample
`, name))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Sections) != 4 {
		t.Fatalf("got %d sections, want 4", len(cfg.Sections))
	}
	for _, i := range []int{0, 2, 3} {
		sec := &cfg.Sections[i]
		if !sec.Anonymous || sec.Name != anonymousSectionName(i+1, "sample") {
			t.Fatalf("unexpected anonymous section at index %d", i)
		}
	}
	if cfg.Sections[0].GetOr("value", "") != "anonymous" {
		t.Fatal("anonymous section was overwritten")
	}
	sec, ok := cfg.Section(name)
	if !ok || sec != &cfg.Sections[1] || sec.Type != "updated" {
		t.Fatal("repeated named section must update its original position")
	}
	if !slices.Equal(sec.GetList("items"), []string{"first", "second"}) {
		t.Fatal("repeated named section lost list ordering")
	}
}

func BenchmarkParseNamedSections(b *testing.B) {
	for _, n := range []int{100, 1000, 5000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var input strings.Builder
			for i := range n {
				fmt.Fprintf(&input, "config sample 'item%06d'\n  option enabled '1'\n", i)
			}
			data := []byte(input.String())
			b.ReportAllocs()
			for b.Loop() {
				cfg, err := Parse(data)
				if err != nil || len(cfg.Sections) != n {
					b.Fatalf("expected %d sections, parse error = %v", n, err)
				}
			}
		})
	}
}

func TestParseOptionListTransition(t *testing.T) {
	const input = `
config s 'one'
    option x 'from-option'
    list x 'from-list'
    list y 'a'
    list y 'b'
    option y 'now-option'
`
	cfg, err := ParseString(input)
	if err != nil {
		t.Fatalf("ParseString failed: %v", err)
	}
	s, _ := cfg.Section("one")
	if _, ok := s.Get("x"); ok {
		t.Fatal("expected option x to be promoted to list")
	}
	if !slices.Equal(s.GetList("x"), []string{"from-option", "from-list"}) {
		t.Fatalf("list x = %v", s.GetList("x"))
	}
	if s.GetList("y") != nil {
		t.Fatalf("expected list y to be cleared by option y, got %v", s.GetList("y"))
	}
	if got := s.GetOr("y", ""); got != "now-option" {
		t.Fatalf("option y = %q, want now-option", got)
	}
}

func TestParseErrors(t *testing.T) {
	cases := []struct {
		name  string
		input string
	}{
		{"option before config", "option a '1'\n"},
		{"list before config", "list a '1'\n"},
		{"too many option arguments", "config s 'a'\noption x '1' '2'\n"},
		{"empty option command", "config s 'a'\noption\n"},
		{"empty list command", "config s 'a'\nlist\n"},
		{"unterminated single quote", "config s 'a\n"},
		{"unterminated double quote", "config s \"a\n"},
		{"unknown directive", "foo bar\n"},
	}
	for _, tc := range cases {
		if _, err := ParseString(tc.input); err == nil {
			t.Errorf("%s: expected error", tc.name)
		}
	}
}

func TestParseRealJustClashConfig(t *testing.T) {
	path := filepath.Join("..", "..", "..", "justclash", "files", "etc", "config", "justclash")
	cfg, err := ParseFile(path)
	if err != nil {
		t.Fatalf("ParseFile(%s) failed: %v", path, err)
	}
	if len(cfg.Sections) != 4 {
		t.Fatalf("got %d sections, want 4", len(cfg.Sections))
	}

	settings, ok := cfg.Section("settings")
	if !ok {
		t.Fatal("missing settings section")
	}
	if got, ok := settings.Get("mihomo_custom_core_url"); !ok || got != "" {
		t.Fatalf("mihomo_custom_core_url = %q, %v", got, ok)
	}
	if got := settings.GetOr("nft_dns_mode", ""); got != "BY RULES" {
		t.Fatalf("nft_dns_mode = %q", got)
	}
	if port, err := settings.GetInt("pbr_priority"); err != nil || port != 169 {
		t.Fatalf("pbr_priority = %d, %v", port, err)
	}

	proxy, ok := cfg.Section("proxy")
	if !ok {
		t.Fatal("missing proxy section")
	}
	if port, err := proxy.GetInt("tproxy_port"); err != nil || port != 7893 {
		t.Fatalf("tproxy_port = %d, %v", port, err)
	}
	if len(proxy.GetList("hosts")) == 0 || len(proxy.GetList("nameserver_policy")) == 0 {
		t.Fatal("expected non-empty hosts and nameserver_policy lists")
	}
	if len(proxy.GetList("fake_ip_exclude_domains")) == 0 || len(proxy.GetList("sniffer_exclude_domain")) == 0 {
		t.Fatal("expected non-empty fake_ip_exclude_domains and sniffer_exclude_domain lists")
	}

	for _, name := range []string{"block_rules", "direct_rules"} {
		sec, ok := cfg.Section(name)
		if !ok {
			t.Fatalf("missing section %q", name)
		}
		if enabled, err := sec.GetBool("enabled"); err != nil || !enabled {
			t.Fatalf("%s.enabled = %v, %v", name, enabled, err)
		}
	}
}

func TestSectionTypedHelpers(t *testing.T) {
	var nilSec *Section
	if got := nilSec.GetTrimmedOr("a", "def"); got != "def" {
		t.Fatalf("nil GetTrimmedOr = %q", got)
	}
	if got := nilSec.GetBoolOr("a", true); !got {
		t.Fatalf("nil GetBoolOr = %v", got)
	}
	if got := nilSec.GetBoolPtr("a"); got != nil {
		t.Fatalf("nil GetBoolPtr = %v", got)
	}
	if got := nilSec.GetIntOr("a", 7); got != 7 {
		t.Fatalf("nil GetIntOr = %d", got)
	}
	if got := nilSec.GetIntPtr("a"); got != nil {
		t.Fatalf("nil GetIntPtr = %v", got)
	}
	if got := nilSec.GetListOrFields("a"); got != nil {
		t.Fatalf("nil GetListOrFields = %v", got)
	}

	cfg, err := ParseString(`
config s 'one'
    option name '  alice  '
    option blank '   '
    option flag 'yes'
    option bad_flag 'maybe'
    option num '42'
    option bad_num 'abc'
    option opt_tokens 'eth0  wlan0'
    list list_tokens 'br-lan br-wan'
    list list_tokens 'wg0'
`)
	if err != nil {
		t.Fatalf("ParseString failed: %v", err)
	}
	sec, _ := cfg.Section("one")
	if got := sec.GetTrimmedOr("name", "fallback"); got != "alice" {
		t.Fatalf("GetTrimmedOr(name) = %q", got)
	}
	if got := sec.GetTrimmedOr("blank", "fallback"); got != "fallback" {
		t.Fatalf("GetTrimmedOr(blank) = %q", got)
	}
	if !sec.GetBoolOr("flag", false) || !sec.GetBoolOr("bad_flag", true) {
		t.Fatal("unexpected GetBoolOr result")
	}
	if p := sec.GetBoolPtr("flag"); p == nil || !*p {
		t.Fatalf("GetBoolPtr(flag) = %v", p)
	}
	if p := sec.GetBoolPtr("bad_flag"); p != nil {
		t.Fatalf("GetBoolPtr(bad_flag) = %v", p)
	}
	if got := sec.GetIntOr("num", 1); got != 42 {
		t.Fatalf("GetIntOr(num) = %d", got)
	}
	if got := sec.GetIntOr("bad_num", 9); got != 9 {
		t.Fatalf("GetIntOr(bad_num) = %d", got)
	}
	if p := sec.GetIntPtr("num"); p == nil || *p != 42 {
		t.Fatalf("GetIntPtr(num) = %v", p)
	}
	if p := sec.GetIntPtr("bad_num"); p != nil {
		t.Fatalf("GetIntPtr(bad_num) = %v", p)
	}
	if !slices.Equal(sec.GetListOrFields("opt_tokens"), []string{"eth0", "wlan0"}) {
		t.Fatalf("GetListOrFields(opt_tokens) = %v", sec.GetListOrFields("opt_tokens"))
	}
	if !slices.Equal(sec.GetListOrFields("list_tokens"), []string{"br-lan", "br-wan", "wg0"}) {
		t.Fatalf("GetListOrFields(list_tokens) = %v", sec.GetListOrFields("list_tokens"))
	}
}
