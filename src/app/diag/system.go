package diag

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	constants "github.com/SaltyMonkey/justclash-go/src/app/constants"
	core "github.com/SaltyMonkey/justclash-go/src/app/core"
	schedule "github.com/SaltyMonkey/justclash-go/src/app/schedule"
	sysinfo "github.com/SaltyMonkey/justclash-go/src/app/sysinfo"
)

func utsString[T ~int8 | ~uint8](raw []T) string {
	buf := make([]byte, 0, len(raw))
	for _, ch := range raw {
		if ch == 0 {
			break
		}
		buf = append(buf, byte(ch))
	}
	return string(buf)
}

func inspectSystemInfo(ctx context.Context, procRoot, corePath string, needCoreVersion bool, readCoreVersion func(context.Context, string) string) string {
	var b strings.Builder

	fmt.Fprintf(&b, "  %s:   %s\n", constants.ProgName, constants.Version)
	if model := sysinfo.Model(); model != "" {
		fmt.Fprintf(&b, "  model:       %s\n", model)
	}

	osRel := sysinfo.ReadOSRelease()
	if osRel.VersionFull != "" {
		fmt.Fprintf(&b, "  openwrt:     %s\n", osRel.VersionFull)
	} else if osRel.Name != "" || osRel.Version != "" {
		fmt.Fprintf(&b, "  openwrt:     %s\n", strings.TrimSpace(osRel.Name+" "+osRel.Version))
	}
	if osRel.Arch != "" {
		fmt.Fprintf(&b, "  arch:        %s\n", osRel.Arch)
	}

	var uts syscall.Utsname
	if err := syscall.Uname(&uts); err == nil {
		fmt.Fprintf(&b, "  kernel:      %s %s\n", utsString(uts.Release[:]), utsString(uts.Machine[:]))
	}

	if memLine := readMemSummary(filepath.Join(procRoot, "meminfo")); memLine != "" {
		fmt.Fprintf(&b, "  memory:      %s\n", memLine)
	}

	for _, mount := range []string{"/tmp", "/overlay"} {
		if line, ok := readStatfsSummary(mount); ok {
			fmt.Fprintf(&b, "  storage:     %s (%s)\n", mount, line)
		}
	}

	coreSummary := inspectCoreBinary(ctx, corePath, needCoreVersion, readCoreVersion)
	fmt.Fprintf(&b, "  core binary: %s\n", coreSummary)

	return b.String()
}

func readMemSummary(meminfoPath string) string {
	raw, err := os.ReadFile(meminfoPath)
	if err != nil {
		return ""
	}
	var totalKB, availKB, freeKB int64
	var hasAvail bool
	for line := range bytes.Lines(raw) {
		fields := bytes.Fields(line)
		if len(fields) < 2 {
			continue
		}
		val, parseErr := strconv.ParseInt(string(fields[1]), 10, 64)
		if parseErr != nil || val < 0 {
			continue
		}
		switch string(fields[0]) {
		case "MemTotal:":
			totalKB = val
		case "MemAvailable:":
			availKB = val
			hasAvail = true
		case "MemFree:":
			freeKB = val
		}
	}
	if totalKB <= 0 {
		return ""
	}
	avail := freeKB
	label := "free"
	if hasAvail {
		avail = availKB
		label = "available"
	}
	return fmt.Sprintf("%.1f MiB %s / %.1f MiB total", float64(avail)/1024, label, float64(totalKB)/1024)
}

func readStatfsSummary(path string) (string, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return "", false
	}
	if st.Blocks == 0 || st.Bsize <= 0 {
		return "", false
	}
	bsize := uint64(st.Bsize)
	avail := uint64(st.Bavail) * bsize
	total := uint64(st.Blocks) * bsize
	return fmt.Sprintf("%s free / %s total", formatBytes(avail), formatBytes(total)), true
}

func formatBytes(n uint64) string {
	const (
		kib = 1024
		mib = 1024 * kib
		gib = 1024 * mib
	)
	switch {
	case n >= gib:
		return fmt.Sprintf("%.1f GiB", float64(n)/gib)
	case n >= mib:
		return fmt.Sprintf("%.1f MiB", float64(n)/mib)
	case n >= kib:
		return fmt.Sprintf("%.1f KiB", float64(n)/kib)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func inspectCoreBinary(ctx context.Context, corePath string, needVersion bool, readVersion func(context.Context, string) string) string {
	info, err := os.Stat(corePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Sprintf("%s (absent)", corePath)
		}
		return fmt.Sprintf("%s (error: %v)", corePath, err)
	}
	parts := []string{fmt.Sprintf("%s (%s, mode=%04o)", corePath, formatBytes(uint64(info.Size())), info.Mode().Perm())}
	if needVersion {
		if readVersion == nil {
			readVersion = core.ReadVersion
		}
		if ver := readVersion(ctx, corePath); ver != "" && ver != constants.NoDataString {
			parts = append(parts, "version="+ver)
		}
	}
	return strings.Join(parts, " ")
}

func inspectTLSCert(path string, now time.Time) string {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Sprintf("%s (absent)", path)
		}
		return fmt.Sprintf("%s (error: %v)", path, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Sprintf("%s (mode=%04o, read error: %v)", path, info.Mode().Perm(), err)
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return fmt.Sprintf("%s (mode=%04o, invalid PEM)", path, info.Mode().Perm())
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return fmt.Sprintf("%s (mode=%04o, parse error: %v)", path, info.Mode().Perm(), err)
	}
	status := "ok"
	if now.After(cert.NotAfter) {
		status = "EXPIRED"
	} else if now.Before(cert.NotBefore) {
		status = "not yet valid"
	}
	return fmt.Sprintf("%s (mode=%04o, expires=%s, %s)", path, info.Mode().Perm(), cert.NotAfter.UTC().Format(time.DateOnly), status)
}

func inspectTLSKeyFile(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Sprintf("%s (absent)", path)
		}
		return fmt.Sprintf("%s (error: %v)", path, err)
	}
	return fmt.Sprintf("%s (present, mode=%04o)", path, info.Mode().Perm())
}

func inspectSchedules(crontabPath string) string {
	lines, err := schedule.List(crontabPath)
	if err != nil {
		return fmt.Sprintf("  error: %v\n", err)
	}
	if len(lines) == 0 {
		return "  (none)\n"
	}
	var b strings.Builder
	for _, line := range lines {
		fmt.Fprintf(&b, "  %s\n", line)
	}
	return b.String()
}
