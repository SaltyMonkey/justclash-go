package orchestrator

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	internalnetlink "github.com/SaltyMonkey/justclash-go/src/internal/netlink"
)

const mainRouteTable = 254

// ResolveControllerBindAddr resolves a Linux network device name to an IP address for the
// Mihomo external controller (preferring IPv4 over non-link-local IPv6). "-" or "" maps to 127.0.0.1.
func ResolveControllerBindAddr(bindInterface string) (string, error) {
	name := strings.TrimSpace(bindInterface)
	if name == "" || name == defaults.BindUnspecified {
		return "127.0.0.1", nil
	}

	ip, err := resolveViaNetInterface(name)
	if err != nil {
		return "", fmt.Errorf("failed to resolve controller bind address for device %q: %w", name, err)
	}
	return ip, nil
}

func resolveViaNetInterface(name string) (string, error) {
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return "", err
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return "", err
	}
	var fallbackV6 string
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok || ipNet.IP == nil {
			continue
		}
		if v4 := ipNet.IP.To4(); v4 != nil {
			return v4.String(), nil
		}
		if fallbackV6 == "" && !ipNet.IP.IsLinkLocalUnicast() {
			fallbackV6 = ipNet.IP.String()
		}
	}
	if fallbackV6 != "" {
		return fallbackV6, nil
	}
	return "", fmt.Errorf("interface %q has no usable IP address", name)
}

// WaitForWAN waits up to maxWait for a default route to appear in the main routing table.
func WaitForWAN(ctx context.Context, maxWait time.Duration) error {
	if maxWait <= 0 {
		return nil
	}
	mgr, err := internalnetlink.New()
	if err != nil {
		return err
	}
	defer mgr.Close()

	deadline := time.Now().Add(maxWait)
	for {
		routes, err := mgr.ListRoutes(mainRouteTable)
		if err == nil {
			for _, r := range routes {
				if r.Dst == nil && (len(r.Gw) > 0 || r.LinkIndex > 0) {
					return nil
				}
				if r.Dst != nil {
					if ones, _ := r.Dst.Mask.Size(); ones == 0 && (len(r.Gw) > 0 || r.LinkIndex > 0) {
						return nil
					}
				}
			}
		}
		if time.Now().After(deadline) {
			return &exitError{reason: "wan_timeout", err: fmt.Errorf("timed out waiting for WAN default route after %s", maxWait)}
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
