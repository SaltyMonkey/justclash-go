package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	fsutil "github.com/SaltyMonkey/justclash-go/src/internal/fsutil"
)

func TestRulesetSnapshot(t *testing.T) {
	dir := t.TempDir()
	user := filepath.Join(dir, "user.json")
	builtin := filepath.Join(dir, "builtin.json")
	raw := []byte("[{\"name\":\"original\"}]\n")
	if err := os.WriteFile(user, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	files, err := SnapshotRulesets(user, builtin)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{user, builtin} {
		if err := os.WriteFile(path, []byte("[]"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if digest, err := files.Digest(user); err != nil || digest != fsutil.SHA256Bytes(raw) {
		t.Fatal("snapshot digest did not preserve the original bytes")
	}
	if _, err := files.Digest(builtin); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("missing file became present in the snapshot")
	}
	items, err := files.LoadCatalog(builtin, user)
	if err != nil || len(items) != 1 || items[0].Name != "original" {
		t.Fatal("catalog was re-read after the snapshot")
	}
}

func TestInferRulesetFormat(t *testing.T) {
	cases := []struct {
		ruleType string
		loc      string
		want     string
	}{
		{"ipcidr", "https://example.com/list.mrs", "text"},
		{"domain", "https://example.com/a.mrs", "mrs"},
		{"domain", "https://example.com/a.txt?v=1", "text"},
		{"domain", "/etc/justclash/a.yaml", "yaml"},
		{"domain", "/etc/justclash/a.list", "text"},
	}
	for _, tc := range cases {
		if got := InferRulesetFormat(tc.ruleType, tc.loc); got != tc.want {
			t.Errorf("InferRulesetFormat(%q, %q) = %q, want %q", tc.ruleType, tc.loc, got, tc.want)
		}
	}
}

func TestUserRulesetsCRUDAndValidation(t *testing.T) {
	dir := t.TempDir()
	builtInPath := filepath.Join(dir, "rulesets.json")
	userPath := filepath.Join(dir, "user.rulesets.json")

	builtInJSON := `[{"name":"Built In","id":"builtin-one","type":"domain","format":"mrs","url":"https://example.com/b.mrs"}]` + "\n"
	if err := os.WriteFile(builtInPath, []byte(builtInJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userPath, []byte("[]\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Reject duplicate against built-in catalog.
	if _, err := AddUserRuleset(builtInPath, userPath, RulesetEntry{
		ID:   "builtin-one",
		Name: "Dup",
		Type: "domain",
		URL:  "https://example.com/dup.mrs",
	}); err == nil {
		t.Fatal("expected error for duplicate built-in id")
	}

	// Reject invalid http:// URL and invalid ipcidr extension.
	if _, err := AddUserRuleset(builtInPath, userPath, RulesetEntry{
		ID:   "bad-http",
		Name: "Bad",
		Type: "domain",
		URL:  "http://example.com/a.mrs",
	}); err == nil {
		t.Fatal("expected error for http:// URL")
	}
	if _, err := AddUserRuleset(builtInPath, userPath, RulesetEntry{
		ID:   "bad-ip",
		Name: "Bad IP",
		Type: "ipcidr",
		URL:  "https://example.com/a.mrs",
	}); err == nil {
		t.Fatal("expected error for ipcidr .mrs URL")
	}
	if _, err := AddUserRuleset(builtInPath, userPath, RulesetEntry{
		ID:   "bad-path",
		Name: "Bad Path",
		Type: "domain",
		URL:  "/etc/../tmp/a.mrs",
	}); err == nil {
		t.Fatal("expected error for dot segment in local path")
	}

	saved, err := AddUserRuleset(builtInPath, userPath, RulesetEntry{
		ID:   "custom-ru",
		Name: "Мои сайты",
		Type: "domain",
		URL:  "https://example.com/custom.yaml",
		Auth: "Bearer secret",
	})
	if err != nil {
		t.Fatalf("AddUserRuleset failed: %v", err)
	}
	if saved.Format != "yaml" {
		t.Fatalf("saved.Format = %q, want yaml", saved.Format)
	}

	info, err := os.Stat(userPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("user rulesets mode = %04o, want 0600", info.Mode().Perm())
	}

	// Reject duplicate against user catalog.
	if _, err := AddUserRuleset(builtInPath, userPath, RulesetEntry{
		ID:   "custom-ru",
		Name: "Dup",
		Type: "domain",
		URL:  "https://example.com/dup.mrs",
	}); err == nil {
		t.Fatal("expected error for duplicate user id")
	}

	items, err := ListRulesets(builtInPath, userPath)
	if err != nil || len(items) != 2 || items[0].Source != "builtin" || items[1].Source != "user" {
		t.Fatalf("ListRulesets = (%+v, %v)", items, err)
	}

	if err := RemoveUserRuleset(userPath, "missing"); err == nil {
		t.Fatal("expected error removing missing id")
	}
	if err := RemoveUserRuleset(userPath, "custom-ru"); err != nil {
		t.Fatalf("RemoveUserRuleset failed: %v", err)
	}
	raw, err := os.ReadFile(userPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(raw)) != "[]" {
		t.Fatalf("expected empty JSON array after removal, got %q", string(raw))
	}
}

func TestReadRulesetsFileRejectsNullEntries(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		body string
	}{
		{name: "null root", body: "null\n"},
		{name: "single null element", body: "[null]\n"},
		{name: "mixed null element", body: `[{"id":"a","name":"A","type":"domain","url":"https://example.com/a.mrs"},null]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(dir, strings.ReplaceAll(tc.name, " ", "_")+".json")
			if err := os.WriteFile(p, []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := ReadRulesetsFile(p, false); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}
