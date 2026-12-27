package openwrt

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDisableBridgeHooks(t *testing.T) {
	dir := t.TempDir()
	v4, v6 := filepath.Join(dir, "v4"), filepath.Join(dir, "v6")
	if changed, err := disableBridgeHooks(v4, v6); changed || err != nil {
		t.Fatal("missing bridge hooks should be ignored")
	}
	for _, path := range []string{v4, v6} {
		if err := os.WriteFile(path, []byte("1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if changed, err := disableBridgeHooks(v4, v6); !changed || err != nil {
		t.Fatalf("disable bridge hooks: %v", err)
	}
	for _, path := range []string{v4, v6} {
		if data, err := os.ReadFile(path); err != nil || string(data) != "0" {
			t.Fatal("bridge hook was not disabled")
		}
	}
	if changed, err := disableBridgeHooks(v4, v6); changed || err != nil {
		t.Fatal("already disabled hooks should be left alone")
	}
	if err := os.WriteFile(v6, []byte("1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if changed, err := disableBridgeHooks(v4, v6); !changed || err != nil {
		t.Fatalf("IPv6-only enabled hook should be disabled: changed=%t err=%v", changed, err)
	}
	if data, err := os.ReadFile(v6); err != nil || string(data) != "0" {
		t.Fatal("IPv6 bridge hook was not disabled")
	}
	if err := os.WriteFile(v4, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if changed, err := disableBridgeHooks(v4, filepath.Join(dir, "missing")); !changed || err != nil {
		t.Fatalf("missing IPv6 hook should not fail disabling IPv4: changed=%t err=%v", changed, err)
	}
	if err := os.WriteFile(v4, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if changed, err := disableBridgeHooks(v4, dir); !changed || err == nil {
		t.Fatalf("partial failure should report changed=true and non-nil err: changed=%t err=%v", changed, err)
	}
}
