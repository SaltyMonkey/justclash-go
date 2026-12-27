package doh

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	rulesets "github.com/SaltyMonkey/justclash-go/src/app/network/rulesets"
)

func TestValidateDoHJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.json")
	v4 := netip.IPv4Unspecified().Next().String()
	v6 := netip.IPv6Unspecified().Next().String()
	for _, tc := range []struct {
		name  string
		body  string
		valid bool
	}{
		{"both families", fmt.Sprintf(`{"ipv4":[%q],"ipv6":[%q]}`, v4, v6), true},
		{"IPv6 only", fmt.Sprintf(`{"ipv6":[%q]}`, v6), true},
		{"wrong family", fmt.Sprintf(`{"ipv6":[%q]}`, v4), false},
		{"empty", "{}", false},
		{"malformed", "{", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := ValidateFile(path); (err == nil) != tc.valid {
				t.Fatalf("ValidateFile() error = %v, want valid = %t", err, tc.valid)
			}
		})
	}
}

func TestLoadPackagedDoHFile(t *testing.T) {
	dohPath := filepath.Join("..", "..", "..", "..", "justclash", "files", "etc", "justclash", "doh.json")
	data, err := LoadFile(dohPath)
	if err != nil {
		t.Fatalf("LoadFile failed: %v", err)
	}
	if len(data.IPv4) == 0 || len(data.IPv6) == 0 {
		t.Fatalf("expected non-empty DoH IPv4/IPv6 lists, got v4=%d v6=%d", len(data.IPv4), len(data.IPv6))
	}
	if _, err := rulesets.ParseIPs(data.IPv4, 4); err != nil {
		t.Fatalf("ParseIPs DoH v4 failed: %v", err)
	}
	if _, err := rulesets.ParseIPs(data.IPv6, 6); err != nil {
		t.Fatalf("ParseIPs DoH v6 failed: %v", err)
	}
}
