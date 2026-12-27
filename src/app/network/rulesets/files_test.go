package rulesets

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadCIDRFileAndRefs(t *testing.T) {
	dir := t.TempDir()
	cidrPath := filepath.Join(dir, "sample.list")
	content := "# comment\n1.1.1.0/24 // inline\n1.1.1.1\n\n2606:4700::1\nbadline\n"
	if err := os.WriteFile(cidrPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	v4, v6, err := ReadCIDRFile(cidrPath, true)
	if err != nil {
		t.Fatalf("ReadCIDRFile failed: %v", err)
	}
	if len(v4) != 1 || v4[0].String() != "1.1.1.0/24" {
		t.Fatalf("unexpected v4: %v", v4)
	}
	if len(v6) != 1 || v6[0].String() != "2606:4700::1/128" {
		t.Fatalf("unexpected v6: %v", v6)
	}

	v4Only, v6Skipped, err := ReadCIDRFile(cidrPath, false)
	if err != nil {
		t.Fatalf("ReadCIDRFile(v4-only) failed: %v", err)
	}
	if len(v4Only) != 1 || v4Only[0].String() != "1.1.1.0/24" || v6Skipped != nil {
		t.Fatalf("unexpected v4-only result: v4=%v v6=%v", v4Only, v6Skipped)
	}

	if got := FilePath(Ref{Name: "cf", Source: "https://example.com/cf.list"}, "/tmp/justclash/rules"); got != filepath.Join("/tmp/justclash/rules", "cf.list") {
		t.Fatalf("unexpected resolved URL path: %q", got)
	}
	if got := FilePath(Ref{Name: "local", Source: cidrPath}, dir); got != cidrPath {
		t.Fatalf("unexpected resolved abs path: %q", got)
	}
}
