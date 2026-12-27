package uci

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseMergesDuplicateNamedSections(t *testing.T) {
	const input = `
config main 'first'
    option a '1'
    option b '2'

config item
    option name 'middle'

config main 'first'
    option b '20'
    option c '30'
`
	cfg, err := ParseString(input)
	if err != nil {
		t.Fatalf("ParseString failed: %v", err)
	}
	if len(cfg.Sections) != 2 {
		t.Fatalf("len(Sections) = %d, want 2 (merged duplicate named section)", len(cfg.Sections))
	}
	if cfg.Sections[0].Name != "first" || !cfg.Sections[1].Anonymous {
		t.Fatalf("section order broken: %+v", cfg.Sections)
	}
	first := &cfg.Sections[0]
	if first.GetOr("a", "") != "1" || first.GetOr("b", "") != "20" || first.GetOr("c", "") != "30" {
		t.Fatalf("unexpected merged options: %+v", first.Options)
	}
	if !slices.Equal(first.order, []string{"a", "b", "c"}) {
		t.Fatalf("order = %v, want [a b c]", first.order)
	}
}

func TestFormatRoundTripAndOrdering(t *testing.T) {
	const input = `package demo

# comment
config main 'settings'
	option z_opt 'last'
	option a_opt 'foo'\''bar'
	option empty ''
	list single_item 'only-one'
	option json_obj '{"k":"v; #1","n":1}'
	option multi 'line1
line2'

config proxies
	option name 'eu1'
`
	cfg, err := ParseString(input)
	if err != nil {
		t.Fatalf("ParseString failed: %v", err)
	}
	// Direct map insertion without Set must still serialize deterministically at the end.
	cfg.Sections[0].Options["direct_b"] = "2"
	cfg.Sections[0].Options["direct_a"] = "1"
	cfg.Sections[0].Set("z_opt", "updated")
	cfg.Sections[0].SetList("tags", []string{"x", "y"})

	raw, err := cfg.Format()
	if err != nil {
		t.Fatalf("Format failed: %v", err)
	}
	out := string(raw)
	if strings.Contains(out, "option empty") {
		t.Fatalf("empty single option should be omitted:\n%s", out)
	}
	// Verify section and key order.
	wantOrder := []string{
		"package demo",
		"config main 'settings'",
		"\toption z_opt 'updated'",
		"\toption a_opt 'foo'\\''bar'",
		"\tlist single_item 'only-one'",
		"\toption json_obj '{\"k\":\"v; #1\",\"n\":1}'",
		"\toption multi 'line1\nline2'",
		"\tlist tags 'x'\n\tlist tags 'y'",
		"\toption direct_a '1'\n\toption direct_b '2'",
		"config proxies\n\toption name 'eu1'",
	}
	prevIdx := -1
	for _, snippet := range wantOrder {
		idx := strings.Index(out, snippet)
		if idx < 0 {
			t.Fatalf("formatted output missing %q:\n%s", snippet, out)
		}
		if idx < prevIdx {
			t.Fatalf("snippet %q appeared out of order:\n%s", snippet, out)
		}
		prevIdx = idx
	}

	reparsed, err := Parse(raw)
	if err != nil {
		t.Fatalf("re-parse formatted output failed: %v\n%s", err, out)
	}
	s, _ := reparsed.Section("settings")
	if s.GetOr("a_opt", "") != "foo'bar" {
		t.Fatalf("apostrophe round-trip mismatch: %q", s.GetOr("a_opt", ""))
	}
	if s.GetOr("json_obj", "") != `{"k":"v; #1","n":1}` {
		t.Fatalf("json round-trip mismatch: %q", s.GetOr("json_obj", ""))
	}
	if s.GetOr("multi", "") != "line1\nline2" {
		t.Fatalf("multiline round-trip mismatch: %q", s.GetOr("multi", ""))
	}
	if !slices.Equal(s.GetList("single_item"), []string{"only-one"}) {
		t.Fatalf("single-item list lost list type: %v", s.GetList("single_item"))
	}
	if !slices.Equal(s.GetList("tags"), []string{"x", "y"}) {
		t.Fatalf("tags list mismatch: %v", s.GetList("tags"))
	}

	// Reject directive injection in identifiers.
	bad := &Config{
		Sections: []Section{{
			Type:    "main",
			Name:    "ok",
			Options: map[string]string{"bad\nkey": "1"},
		}},
	}
	if _, err := bad.Format(); err == nil {
		t.Fatal("expected Format to reject invalid identifier")
	}
}

func TestEditNoOpSymlinkAndMode(t *testing.T) {
	dir := t.TempDir()
	realPath := filepath.Join(dir, "real-config")
	linkPath := filepath.Join(dir, "link-config")
	orig := "# keep me\nconfig main 'settings'\n\toption enabled '1'\n\toption empty ''\n"
	if err := os.WriteFile(realPath, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(realPath, past, past); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realPath, linkPath); err != nil {
		t.Fatal(err)
	}

	// No-op edit must leave file bytes, comments, and mtime untouched.
	changed, err := Edit(linkPath, func(_ *Config) error { return nil })
	if err != nil || changed {
		t.Fatalf("no-op Edit = (%v, %v), want (false, nil)", changed, err)
	}
	if raw, _ := os.ReadFile(realPath); string(raw) != orig {
		t.Fatalf("no-op Edit modified file: %q", raw)
	}
	if info, err := os.Stat(realPath); err != nil || !info.ModTime().Equal(past) {
		t.Fatalf("no-op Edit changed mtime: %v (err=%v)", info, err)
	}

	// Real edit follows symlink, writes atomically, and preserves 0600 mode.
	changed, err = Edit(linkPath, func(cfg *Config) error {
		sec, _ := cfg.Section("settings")
		sec.Set("enabled", "0")
		return nil
	})
	if err != nil || !changed {
		t.Fatalf("real Edit = (%v, %v), want (true, nil)", changed, err)
	}
	if info, err := os.Lstat(linkPath); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected symlink to remain intact, info=%v err=%v", info, err)
	}
	if info, err := os.Stat(realPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("expected target mode 0600, info=%v err=%v", info, err)
	}
	got, _ := os.ReadFile(realPath)
	if string(got) != "config main 'settings'\n\toption enabled '0'\n" {
		t.Fatalf("unexpected edited content: %q", got)
	}

	// Invalid mutation must fail without touching the file.
	if changed, err := Edit(linkPath, func(cfg *Config) error {
		sec, _ := cfg.Section("settings")
		sec.Set("bad key", "1")
		return nil
	}); err == nil || changed {
		t.Fatalf("expected error on invalid key, got (%v, %v)", changed, err)
	}
	if afterFail, _ := os.ReadFile(realPath); string(afterFail) != string(got) {
		t.Fatalf("file changed after failed Edit: %q", afterFail)
	}
}

func TestParseLibUCICompatibility(t *testing.T) {
	const input = "config s 'a'; option x '1'#inline\n" +
		"\toption x ''\n" +
		"\tlist y '1'\n" +
		"\toption y ''\n" +
		"\toption z ''\n" +
		"\tlist z '1'\n" +
		"\tlist z '2'\n" +
		"\toption w\n" +
		"\tlist u\n" +
		"\t;;\n" +
		"config s 'b'; option v val#comment\n"
	cfg, err := ParseString(input)
	if err != nil {
		t.Fatalf("ParseString failed: %v", err)
	}
	if len(cfg.Sections) != 2 {
		t.Fatalf("len(Sections) = %d, want 2", len(cfg.Sections))
	}
	a, _ := cfg.Section("a")
	if a.GetOr("x", "") != "1" {
		t.Fatalf("empty option overwrote x: %q", a.GetOr("x", ""))
	}
	if !slices.Equal(a.GetList("y"), []string{"1"}) {
		t.Fatalf("empty option overwrote list y: %v", a.GetList("y"))
	}
	if !slices.Equal(a.GetList("z"), []string{"1", "2"}) {
		t.Fatalf("empty option leaked into list z: %v", a.GetList("z"))
	}
	if v, ok := a.Get("w"); !ok || v != "" {
		t.Fatalf("bare option w = (%q, %v), want (\"\", true)", v, ok)
	}
	if !slices.Equal(a.GetList("u"), []string{""}) {
		t.Fatalf("bare list u = %v, want [\"\"]", a.GetList("u"))
	}
	b, _ := cfg.Section("b")
	if b.GetOr("v", "") != "val" {
		t.Fatalf("inline # comment leaked into v: %q", b.GetOr("v", ""))
	}

	// Verify order when an earlier empty option is later set to a real value.
	ordCfg, err := ParseString("config s 'a'\n\toption x ''\n\toption y '1'\n\toption x '2'\n\toption y ''\n")
	if err != nil {
		t.Fatalf("ParseString(order) failed: %v", err)
	}
	ordSec, _ := ordCfg.Section("a")
	if !slices.Equal(ordSec.order, []string{"y", "x"}) {
		t.Fatalf("order = %v, want [y x]", ordSec.order)
	}
}

func TestAnonymousSectionNamesAndStrictBool(t *testing.T) {
	cfg, err := ParseString("config settings 'settings'\n\nconfig section\n\toption a 'b'\n\nconfig settings 'settings'\n\toption c 'd'\n\nconfig section ''\n")
	if err != nil {
		t.Fatalf("ParseString failed: %v", err)
	}
	if len(cfg.Sections) != 3 {
		t.Fatalf("len(Sections) = %d, want 3", len(cfg.Sections))
	}
	// Match real OpenWrt libuci section IDs; repeated named section does not bump counter.
	if cfg.Sections[1].Name != "cfg02d2da" || cfg.Sections[2].Name != "cfg03d2da" {
		t.Fatalf("unexpected anonymous names: %q, %q", cfg.Sections[1].Name, cfg.Sections[2].Name)
	}
	if anonymousSectionName(1, "defaults") != "cfg01e63d" || anonymousSectionName(3, "zone") != "cfg03dc81" || anonymousSectionName(5, "rule") != "cfg0592bd" {
		t.Fatalf("libuci hash vector mismatch")
	}

	bcfg, err := ParseString("config s 'b'\n\toption upper 'TRUE'\n\toption padded ' 1 '\n\toption valid 'yes'\n")
	if err != nil {
		t.Fatal(err)
	}
	sec, _ := bcfg.Section("b")
	if v, err := sec.GetBool("valid"); err != nil || !v {
		t.Fatalf("GetBool(valid) = (%v, %v)", v, err)
	}
	for _, key := range []string{"upper", "padded"} {
		if _, err := sec.GetBool(key); err == nil {
			t.Errorf("GetBool(%s) should reject non-canonical value", key)
		}
	}
}
