package openwrt

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"
)

func TestFormatNFTablesSetCounts(t *testing.T) {
	start := netip.IPv6Unspecified().Next()
	end := start.Next().Next()
	raw := []byte(fmt.Sprintf(`{"nftables":[{"set":{"name":"sample","type":"ipv6_addr","elem":[
		"single",{"prefix":{"addr":"sample","len":32}},{"range":[%q,%q]},
		{"range":["a","b"]},{"range":["incomplete"]},{"unknown":true}
	]}}]}`, start.String(), end.String()))
	for _, unsafe := range []bool{false, true} {
		out, err := formatNFTablesJSON("test", raw, unsafe)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out, "sample (ipv6): 5 element(s)") {
			t.Errorf("wrong expanded set count (unsafe=%t)", unsafe)
		}
		if !unsafe && strings.Contains(out, "    - ") {
			t.Error("summary contains set entries")
		}
		if unsafe {
			want := []string{"single", "sample/32", start.String() + "/128", start.Next().String() + "/127", "a-b"}
			if !strings.HasSuffix(out, "    - "+strings.Join(want, "\n    - ")+"\n") {
				t.Error("unexpected expanded set entries or order")
			}
		}
	}
}

func BenchmarkFormatNFTablesJSON(b *testing.B) {
	const elem = `{"prefix":{"addr":"sample","len":32}}`
	raw := []byte(`{"nftables":[{"set":{"name":"sample","elem":[` + strings.Repeat(elem+",", 4999) + elem + "]}}]}")
	b.ReportAllocs()
	for b.Loop() {
		if _, err := formatNFTablesJSON("test", raw, false); err != nil {
			b.Fatal(err)
		}
	}
}

func TestFormatNFTablesJSON(t *testing.T) {
	sample := `{
		"nftables": [
			{"metainfo": {"version": "1.1.6", "json_schema_version": 1}},
			{"table": {"family": "inet", "name": "justclash_tproxy", "handle": 1}},
			{"set": {"name": "fake_ips", "type": "ipv4_addr", "flags": ["interval"], "elem": [{"prefix": {"addr": "198.18.0.0", "len": 22}}]}},
			{"set": {"name": "inbound_interfaces", "type": "ifname", "elem": ["br-lan"]}},
			{"set": {"name": "ruleset_tg", "type": "ipv4_addr", "flags": ["interval"], "elem": [{"range": ["91.108.4.0", "91.108.23.255"]}]}},
			{"set": {"name": "__set0", "type": "inet_proto", "elem": ["tcp", "udp"]}},
			{"chain": {"name": "prerouting", "type": "filter", "hook": "prerouting", "prio": -150}},
			{"rule": {"chain": "prerouting", "comment": "Bypass IPv6 traffic"}}
		]
	}`
	safeOut, err := formatNFTablesJSON("justclash_tproxy", []byte(sample), false)
	if err != nil {
		t.Fatalf("formatNFTablesJSON safe failed: %v", err)
	}
	for _, want := range []string{
		"Table inet justclash_tproxy: present",
		"prerouting (filter prerouting prio=-150): 1 rule(s)",
		"[1] Bypass IPv6 traffic",
		"Sets (3):",
		"fake_ips (ipv4): 1 element(s)",
		"inbound_interfaces (ifname): 1 element(s)",
		"ruleset_tg (ipv4): 3 element(s)",
	} {
		if !strings.Contains(safeOut, want) {
			t.Errorf("safe output missing %q:\n%s", want, safeOut)
		}
	}
	if strings.Contains(safeOut, "198.18.0.0/22") || strings.Contains(safeOut, "__set0") {
		t.Errorf("unexpected element or anon set leaked into safe output:\n%s", safeOut)
	}

	unsafeOut, err := formatNFTablesJSON("justclash_tproxy", []byte(sample), true)
	if err != nil {
		t.Fatalf("formatNFTablesJSON unsafe failed: %v", err)
	}
	for _, want := range []string{"- 198.18.0.0/22", "- br-lan", "- 91.108.4.0/22", "- 91.108.8.0/21", "- 91.108.16.0/21"} {
		if !strings.Contains(unsafeOut, want) {
			t.Errorf("unsafe output missing %q:\n%s", want, unsafeOut)
		}
	}
}
