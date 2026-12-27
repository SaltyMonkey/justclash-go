package sysinfo

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"

	fsutil "github.com/SaltyMonkey/justclash-go/src/internal/fsutil"
	internalnetlink "github.com/SaltyMonkey/justclash-go/src/internal/netlink"
)

const mainRouteTable = 254

// OSRelease contains the operating system metadata used by JustClash.
type OSRelease struct {
	Arch        string
	Name        string
	Version     string
	VersionFull string
}

// NetInterface describes a Linux network interface for MAC selection.
type NetInterface struct {
	Name  string
	Index int
	Up    bool
	MAC   string
}

// NormalizeMAC strips colons, rejects zero/multicast/invalid MACs, and returns lowercase 12-char hex.
func NormalizeMAC(raw string) (string, bool) {
	cleaned := strings.ReplaceAll(strings.TrimSpace(raw), ":", "")
	if len(cleaned) != 12 {
		return "", false
	}
	lower := strings.ToLower(cleaned)
	if lower == "000000000000" {
		return "", false
	}
	decoded, err := hex.DecodeString(lower)
	if err != nil {
		return "", false
	}
	// Reject multicast bit (LSB of the first octet).
	if decoded[0]&1 != 0 {
		return "", false
	}
	return lower, true
}

// ComputeHWID computes the SHA-256 hardware identifier matching system_info.sh.
func ComputeHWID(mac, boardName, arch string) string {
	return fsutil.SHA256String(fmt.Sprintf("hwid_%s%s%s", mac, boardName, arch))
}

// DeviceInfo contains the identity and metadata used for provider requests.
type DeviceInfo struct {
	HWID  string
	OS    OSRelease
	Model string
}

// ReadDeviceInfo uses the same OS release for the identifier and provider headers.
func ReadDeviceInfo(ctx context.Context) (DeviceInfo, error) {
	info, err := readIdentity(ctx)
	if err != nil {
		return DeviceInfo{}, err
	}
	info.Model = Model()
	return info, nil
}

// GenerateHWID skips the model lookup when only the identifier is needed.
func GenerateHWID(ctx context.Context) (string, error) {
	info, err := readIdentity(ctx)
	return info.HWID, err
}

func readIdentity(_ context.Context) (DeviceInfo, error) {
	mac, err := readInterfaceMAC()
	if err != nil {
		return DeviceInfo{}, err
	}
	boardName := readBoardName()
	release := ReadOSRelease()
	return DeviceInfo{HWID: ComputeHWID(mac, boardName, release.Arch), OS: release}, nil
}

func readInterfaceMAC() (string, error) {
	var defaultIndices []int
	if mgr, err := internalnetlink.New(); err == nil {
		if routes, listErr := mgr.ListRoutes(mainRouteTable); listErr == nil {
			for _, r := range routes {
				if r.LinkIndex <= 0 {
					continue
				}
				if r.Dst == nil {
					defaultIndices = append(defaultIndices, r.LinkIndex)
					continue
				}
				if ones, _ := r.Dst.Mask.Size(); ones == 0 {
					defaultIndices = append(defaultIndices, r.LinkIndex)
				}
			}
		}
		mgr.Close()
	}

	netIfaces, err := net.Interfaces()
	if err != nil {
		return "", fmt.Errorf("list network interfaces: %w", err)
	}
	ifaces := make([]NetInterface, 0, len(netIfaces))
	for _, nif := range netIfaces {
		ifaces = append(ifaces, NetInterface{
			Name:  nif.Name,
			Index: nif.Index,
			Up:    nif.Flags&net.FlagUp != 0,
			MAC:   nif.HardwareAddr.String(),
		})
	}
	return SelectInterfaceMAC(defaultIndices, ifaces)
}

// SelectInterfaceMAC chooses the first valid MAC from default-route interfaces,
// falling back to non-loopback, non-bridge active interfaces sorted by name.
func SelectInterfaceMAC(defaultRouteIndices []int, ifaces []NetInterface) (string, error) {
	byIndex := make(map[int]NetInterface, len(ifaces))
	for _, iface := range ifaces {
		byIndex[iface.Index] = iface
	}
	for _, idx := range defaultRouteIndices {
		iface, ok := byIndex[idx]
		if !ok || !iface.Up {
			continue
		}
		if mac, valid := NormalizeMAC(iface.MAC); valid {
			return mac, nil
		}
	}

	sorted := append([]NetInterface(nil), ifaces...)
	slices.SortFunc(sorted, func(a, b NetInterface) int {
		return strings.Compare(a.Name, b.Name)
	})
	for _, iface := range sorted {
		if !iface.Up || iface.Name == "lo" || strings.HasPrefix(iface.Name, "br-") {
			continue
		}
		if mac, valid := NormalizeMAC(iface.MAC); valid {
			return mac, nil
		}
	}
	return "", errors.New("no valid interface MAC address found for HWID")
}
