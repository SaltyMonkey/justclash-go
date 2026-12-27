package nftables

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTableCommands(t *testing.T) {
	const fakeNFT = `#!/bin/sh
echo "$*" >> "$0.calls"
case "$*" in
    "-j list tables") echo "$TABLES_JSON" ;;
    "-f -") while IFS= read -r line; do echo "$line" >> "$0.calls"; done ;;
    *"list table inet sample") [ -z "$FAIL_LIST" ] || exit 1; echo result ;;
    *) exit 1 ;;
esac
`
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("FAIL_LIST", "")
	bin := filepath.Join(dir, "nft")
	if err := os.WriteFile(bin, []byte(fakeNFT), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if raw, ok, err := ListTableJSON(ctx, "sample"); err != nil || !ok || len(raw) == 0 {
		t.Fatalf("list JSON: exists=%t, err=%v", ok, err)
	}
	for _, terse := range []bool{false, true} {
		if text, ok, err := ListTableText(ctx, "sample", terse); err != nil || !ok || text == "" {
			t.Fatalf("list text: exists=%t, err=%v", ok, err)
		}
	}
	if err := Remove(ctx, "sample"); err != nil {
		t.Fatal(err)
	}
	calls, err := os.ReadFile(bin + ".calls")
	const want = "-j list table inet sample\nlist table inet sample\n-t list table inet sample\n-f -\ntable inet sample\ndelete table inet sample"
	if err != nil || strings.TrimSpace(string(calls)) != want {
		t.Fatalf("unexpected nft commands: %q, err=%v", calls, err)
	}

	t.Setenv("FAIL_LIST", "1")
	t.Setenv("TABLES_JSON", `{"nftables":[]}`)
	if _, ok, err := ListTableJSON(ctx, "sample"); err != nil || ok {
		t.Fatalf("missing table: exists=%t, err=%v", ok, err)
	}
	t.Setenv("TABLES_JSON", `{"nftables":[{"table":{"family":"inet","name":"sample"}}]}`)
	if _, _, err := ListTableText(ctx, "sample", true); err == nil {
		t.Fatal("listing failure for a present table was suppressed")
	}
	t.Setenv("TABLES_JSON", "invalid")
	if _, _, err := ListTableJSON(ctx, "sample"); err == nil {
		t.Fatal("failed probe was treated as a missing table")
	}
}
