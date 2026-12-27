package doh

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"

	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
)

// Data matches the JSON format of /etc/justclash/doh.json.
type Data struct {
	IPv4 []string `json:"ipv4"`
	IPv6 []string `json:"ipv6"`
}

// LoadFile reads and decodes /etc/justclash/doh.json.
func LoadFile(path string) (Data, error) {
	data, err := jsonutil.DecodeFile[Data](path)
	if err != nil {
		return Data{}, fmt.Errorf("load DoH IP list %q: %w", path, err)
	}
	return data, nil
}

// ValidateFile checks the catalog before an update is published.
func ValidateFile(path string) error {
	parsed, err := LoadFile(path)
	if err != nil {
		return err
	}
	if len(parsed.IPv4) == 0 && len(parsed.IPv6) == 0 {
		return errors.New("DoH resolver list is empty")
	}
	for _, raw := range parsed.IPv4 {
		addr, err := netip.ParseAddr(strings.TrimSpace(raw))
		if err != nil || !addr.Is4() {
			return fmt.Errorf("invalid IPv4 DoH address %q", raw)
		}
	}
	for _, raw := range parsed.IPv6 {
		addr, err := netip.ParseAddr(strings.TrimSpace(raw))
		if err != nil || !addr.Is6() {
			return fmt.Errorf("invalid IPv6 DoH address %q", raw)
		}
	}
	return nil
}
