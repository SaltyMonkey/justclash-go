package ipset

import (
	"net/netip"
	"slices"
	"testing"

	netipx "go4.org/netipx"
)

func TestMergePrefixes(t *testing.T) {
	got, err := MergePrefixes([]string{
		" 10.0.0.0/25 ",
		"10.0.0.128/25",
		"10.0.0.42",
		"",
		"2001:db8::1",
		"2001:db8::/127",
	})
	if err != nil {
		t.Fatalf("MergePrefixes returned unexpected error: %v", err)
	}

	want := []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/24"),
		netip.MustParsePrefix("2001:db8::/127"),
	}
	if !slices.Equal(got, want) {
		t.Fatalf("MergePrefixes() = %v, want %v", got, want)
	}
}

func TestMergePrefixesInvalidInput(t *testing.T) {
	if _, err := MergePrefixes([]string{"not-an-ip"}); err == nil {
		t.Fatal("expected error for invalid IP input")
	}
	if _, err := MergePrefixes([]string{"10.0.0.1/99"}); err == nil {
		t.Fatal("expected error for invalid CIDR input")
	}
}

func TestMergeRanges(t *testing.T) {
	r1, err := netipx.ParseIPRange("192.0.2.1-192.0.2.10")
	if err != nil {
		t.Fatal(err)
	}
	r2, err := netipx.ParseIPRange("192.0.2.11-192.0.2.20")
	if err != nil {
		t.Fatal(err)
	}

	set, err := MergeRanges([]netipx.IPRange{r1, r2})
	if err != nil {
		t.Fatalf("MergeRanges returned unexpected error: %v", err)
	}

	ranges := set.Ranges()
	if len(ranges) != 1 {
		t.Fatalf("expected 1 merged range, got %d: %v", len(ranges), ranges)
	}
	if ranges[0].From() != netip.MustParseAddr("192.0.2.1") || ranges[0].To() != netip.MustParseAddr("192.0.2.20") {
		t.Fatalf("unexpected merged range: %v", ranges[0])
	}
}
