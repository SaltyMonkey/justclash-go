package config

import (
	"testing"

	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

func TestFilteredUCIHashIgnoresRuntimeSettings(t *testing.T) {
	c1, err := uci.ParseString(`
config main 'settings'
    option ipv6_enabled '0'
    option wait_for_wan '0'
    option mihomo_gogc '50'
    option nft_apply_changes '1'
config proxy 'proxy'
    option tproxy_port '7893'
`)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := uci.ParseString(`
config main 'settings'
    option ipv6_enabled '0'
    option wait_for_wan '1'
    option mihomo_gogc '100'
    option nft_apply_changes '0'
config proxy 'proxy'
    option tproxy_port '7893'
`)
	if err != nil {
		t.Fatal(err)
	}
	c3, err := uci.ParseString(`
config main 'settings'
    option ipv6_enabled '1'
config proxy 'proxy'
    option tproxy_port '7893'
`)
	if err != nil {
		t.Fatal(err)
	}

	h1, err := FilteredUCIHash(c1)
	if err != nil {
		t.Fatal(err)
	}
	h2, err := FilteredUCIHash(c2)
	if err != nil {
		t.Fatal(err)
	}
	h3, err := FilteredUCIHash(c3)
	if err != nil {
		t.Fatal(err)
	}
	if h1 != h2 {
		t.Fatalf("expected runtime-only settings ignored: %s != %s", h1, h2)
	}
	if h1 == h3 {
		t.Fatal("expected ipv6_enabled change to change hash")
	}
}
