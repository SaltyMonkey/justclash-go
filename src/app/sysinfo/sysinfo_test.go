package sysinfo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseOSRelease(t *testing.T) {
	const input = `
NAME="OpenWrt"
VERSION_ID="25.12.4"
OPENWRT_RELEASE="OpenWrt 25.12.4 r0"
OPENWRT_ARCH='x86_64'
`
	got := ParseOSRelease(input)
	if got.Name != "OpenWrt" || got.Version != "25.12.4" || got.Arch != "x86_64" || got.VersionFull != "OpenWrt 25.12.4 r0" {
		t.Fatalf("unexpected OSRelease: %+v", got)
	}
}

func TestNormalizeMAC(t *testing.T) {
	if mac, ok := NormalizeMAC("AA:BB:CC:DD:EE:FF"); !ok || mac != "aabbccddeeff" {
		t.Fatalf("got %q, %v", mac, ok)
	}
	for _, bad := range []string{"", "00:00:00:00:00:00", "01:02:03:04:05:06", "zz:00:00:00:00:00", "aa:bb:cc"} {
		if _, ok := NormalizeMAC(bad); ok {
			t.Errorf("NormalizeMAC(%q): expected invalid", bad)
		}
	}
}

func TestSelectInterfaceMAC(t *testing.T) {
	ifaces := []NetInterface{
		{Name: "lo", Index: 1, Up: true, MAC: "00:00:00:00:00:00"},
		{Name: "br-lan", Index: 2, Up: true, MAC: "aa:bb:cc:00:00:01"},
		{Name: "eth1", Index: 4, Up: true, MAC: "02:00:00:00:00:02"},
		{Name: "eth0", Index: 3, Up: true, MAC: "DE:AD:BE:EF:00:01"},
	}

	mac, err := SelectInterfaceMAC([]int{3}, ifaces)
	if err != nil {
		t.Fatalf("SelectInterfaceMAC failed: %v", err)
	}
	if mac != "deadbeef0001" {
		t.Fatalf("mac = %q, want deadbeef0001", mac)
	}

	// Fallback ignores lo and br-lan and selects deterministically by sorted name.
	fallbackMAC, err := SelectInterfaceMAC(nil, ifaces)
	if err != nil {
		t.Fatalf("fallback failed: %v", err)
	}
	if fallbackMAC != "deadbeef0001" {
		t.Fatalf("fallback mac = %q, want deadbeef0001", fallbackMAC)
	}
}

func TestComputeHWID(t *testing.T) {
	got := ComputeHWID("aabbccddeeff", "generic", "x86_64")
	if len(got) != 64 {
		t.Fatalf("expected 64-char sha256 hex, got %d (%q)", len(got), got)
	}
}

func TestReadBoardNameFrom(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	if got := readBoardNameFrom(missing); got != "OWRT Router" {
		t.Fatalf("missing = %q, want OWRT Router", got)
	}
	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, []byte("  \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := readBoardNameFrom(empty); got != "OWRT Router" {
		t.Fatalf("empty = %q, want OWRT Router", got)
	}
	valid := filepath.Join(dir, "valid")
	if err := os.WriteFile(valid, []byte("cudy,tr3000-v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := readBoardNameFrom(valid); got != "cudy,tr3000-v1" {
		t.Fatalf("valid = %q, want cudy,tr3000-v1", got)
	}
}
