package procnet

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
)

func formatTestProcAddr(ip netip.Addr, port uint16) string {
	if ip.Is4() {
		b := ip.As4()
		return fmt.Sprintf("%08X:%04X", binary.NativeEndian.Uint32(b[:]), port)
	}
	b := ip.As16()
	return fmt.Sprintf("%08X%08X%08X%08X:%04X",
		binary.NativeEndian.Uint32(b[0:4]),
		binary.NativeEndian.Uint32(b[4:8]),
		binary.NativeEndian.Uint32(b[8:12]),
		binary.NativeEndian.Uint32(b[12:16]),
		port,
	)
}

func TestParseAddrPort(t *testing.T) {
	v4, port, ok := ParseAddrPort(formatTestProcAddr(netip.MustParseAddr("127.0.0.1"), 1053))
	if !ok || v4 != netip.MustParseAddr("127.0.0.1") || port != 1053 {
		t.Fatalf("ParseAddrPort v4 = (%v, %d, %v)", v4, port, ok)
	}
	v6, port, ok := ParseAddrPort(formatTestProcAddr(netip.MustParseAddr("::1"), 7893))
	if !ok || v6 != netip.MustParseAddr("::1") || port != 7893 {
		t.Fatalf("ParseAddrPort v6 = (%v, %d, %v)", v6, port, ok)
	}
	mapped, port, ok := ParseAddrPort(formatTestProcAddr(netip.MustParseAddr("::ffff:127.0.0.1"), 9090))
	if !ok || mapped != netip.MustParseAddr("127.0.0.1") || port != 9090 {
		t.Fatalf("ParseAddrPort mapped = (%v, %d, %v)", mapped, port, ok)
	}
}

func TestReadSocketsAndListeningPorts(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadSockets(dir, false, TCPStateListen, false); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist for empty dir, got %v", err)
	}
	if _, err := ListeningPorts(dir); err == nil {
		t.Fatal("expected error for empty procnet dir")
	}

	tcp := "  sl  local_address rem_address   st\n" +
		"   0: " + formatTestProcAddr(netip.MustParseAddr("127.0.0.1"), 7893) + " 00000000:0000 0A\n" +
		"   1: " + formatTestProcAddr(netip.MustParseAddr("127.0.0.1"), 7894) + " 08080808:01BB 01\n"
	udp := "  sl  local_address rem_address   st\n" +
		"   0: " + formatTestProcAddr(netip.MustParseAddr("127.0.0.1"), 1053) + " 00000000:0000 07\n" +
		"   1: " + formatTestProcAddr(netip.MustParseAddr("127.0.0.1"), 9090) + " 01010101:0035 07\n"
	if err := os.WriteFile(filepath.Join(dir, "tcp"), []byte(tcp), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "udp"), []byte(udp), 0o600); err != nil {
		t.Fatal(err)
	}

	ports, err := ListeningPorts(dir)
	if err != nil {
		t.Fatalf("ListeningPorts failed: %v", err)
	}
	if _, ok := ports[7893]; !ok {
		t.Fatalf("expected TCP 7893, got %v", ports)
	}
	if _, ok := ports[1053]; !ok {
		t.Fatalf("expected UDP 1053, got %v", ports)
	}
	if _, ok := ports[7894]; ok {
		t.Fatalf("expected established TCP 7894 ignored, got %v", ports)
	}
	if _, ok := ports[9090]; ok {
		t.Fatalf("expected connected UDP 9090 ignored, got %v", ports)
	}

	udpAll, err := ReadSockets(dir, true, UDPStateClose, false)
	if err != nil || len(udpAll) != 2 {
		t.Fatalf("ReadSockets(udp, zeroRem=false) = (%+v, %v), want 2 entries", udpAll, err)
	}
}
