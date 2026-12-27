package procnet

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	// TCPStateListen is the Linux /proc/net/tcp state hex code for TCP_LISTEN.
	TCPStateListen = "0A"

	// UDPStateClose is the Linux /proc/net/udp state hex code for an unbound/listening UDP socket.
	UDPStateClose = "07"
)

// Socket describes a local socket entry parsed from /proc/net/{tcp,tcp6,udp,udp6}.
type Socket struct {
	Addr       netip.Addr
	Port       uint16
	RemotePort uint16
	State      string
	UDP        bool
}

// ListeningPorts parses procNetDir/{tcp,tcp6,udp,udp6} and returns bound listening ports.
func ListeningPorts(procNetDir string) (map[int]struct{}, error) {
	ports := make(map[int]struct{})
	foundAny := false

	for _, table := range []struct {
		udp       bool
		wantState string
		zeroRem   bool
	}{
		{udp: false, wantState: TCPStateListen, zeroRem: false},
		{udp: true, wantState: UDPStateClose, zeroRem: true},
	} {
		sockets, err := ReadSockets(procNetDir, table.udp, table.wantState, table.zeroRem)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, err
		}
		foundAny = true
		for _, s := range sockets {
			if s.Port > 0 {
				ports[int(s.Port)] = struct{}{}
			}
		}
	}
	if !foundAny {
		return nil, fmt.Errorf("no proc net socket tables found in %q", procNetDir)
	}
	return ports, nil
}

// ReadSockets parses procNetDir/{tcp,tcp6} (or {udp,udp6} when udp is true) and returns
// sockets matching wantState. When requireZeroRemotePort is true, only entries with remote port 0
// are included. Missing files are skipped; os.ErrNotExist is returned when none exist.
func ReadSockets(procNetDir string, udp bool, wantState string, requireZeroRemotePort bool) ([]Socket, error) {
	names := []string{"tcp", "tcp6"}
	if udp {
		names = []string{"udp", "udp6"}
	}

	var out []Socket
	readAny := false
	var firstErr error
	for _, name := range names {
		path := filepath.Join(procNetDir, name)
		f, err := os.Open(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if firstErr == nil {
				firstErr = fmt.Errorf("open %q: %w", path, err)
			}
			continue
		}
		readAny = true
		parseErr := parseFile(f, udp, wantState, requireZeroRemotePort, &out)
		_ = f.Close()
		if parseErr != nil {
			return nil, fmt.Errorf("parse %q: %w", path, parseErr)
		}
	}
	if !readAny {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, os.ErrNotExist
	}
	return out, nil
}

func parseFile(f *os.File, udp bool, wantState string, requireZeroRemotePort bool, out *[]Socket) error {
	scanner := bufio.NewScanner(f)
	first := true
	for scanner.Scan() {
		if first {
			first = false
			continue
		}
		fields := strings.Fields(scanner.Text())
		if len(fields) < 4 || !strings.EqualFold(fields[3], wantState) {
			continue
		}
		remPort, remOK := parsePort(fields[2])
		if requireZeroRemotePort && (!remOK || remPort != 0) {
			continue
		}
		addr, port, ok := ParseAddrPort(fields[1])
		if !ok {
			continue
		}
		*out = append(*out, Socket{
			Addr:       addr,
			Port:       port,
			RemotePort: remPort,
			State:      strings.Clone(fields[3]),
			UDP:        udp,
		})
	}
	return scanner.Err()
}

// ParseAddrPort parses a hex "<ip>:<port>" field from /proc/net/{tcp,tcp6,udp,udp6}.
// IPv4-mapped IPv6 addresses are unmapped to IPv4.
func ParseAddrPort(raw string) (netip.Addr, uint16, bool) {
	hexIP, hexPort, ok := strings.Cut(raw, ":")
	if !ok {
		return netip.Addr{}, 0, false
	}
	portNum, err := strconv.ParseUint(hexPort, 16, 16)
	if err != nil {
		return netip.Addr{}, 0, false
	}
	addr, ok := parseHexIP(hexIP)
	if !ok {
		return netip.Addr{}, 0, false
	}
	return addr, uint16(portNum), true
}

func parsePort(raw string) (uint16, bool) {
	_, hexPort, ok := strings.Cut(raw, ":")
	if !ok {
		return 0, false
	}
	portNum, err := strconv.ParseUint(hexPort, 16, 16)
	if err != nil {
		return 0, false
	}
	return uint16(portNum), true
}

func parseHexIP(hexIP string) (netip.Addr, bool) {
	switch len(hexIP) {
	case 8:
		val, err := strconv.ParseUint(hexIP, 16, 32)
		if err != nil {
			return netip.Addr{}, false
		}
		var b [4]byte
		binary.NativeEndian.PutUint32(b[:], uint32(val))
		return netip.AddrFrom4(b), true
	case 32:
		var b [16]byte
		for i := range 4 {
			val, err := strconv.ParseUint(hexIP[i*8:(i+1)*8], 16, 32)
			if err != nil {
				return netip.Addr{}, false
			}
			binary.NativeEndian.PutUint32(b[i*4:(i+1)*4], uint32(val))
		}
		return netip.AddrFrom16(b).Unmap(), true
	default:
		return netip.Addr{}, false
	}
}
