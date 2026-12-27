package config

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	schedule "github.com/SaltyMonkey/justclash-go/src/app/schedule"
)

const httpStatusTerm = `[ ]*0*[1-5][0-9]{2}[ ]*(-[ ]*0*[1-5][0-9]{2}[ ]*)?`

var (
	namePattern       = regexp.MustCompile(`^[-A-Za-z0-9_]{1,64}$`)
	githubRepoPattern = regexp.MustCompile(`^[^/\s?#]+/[^/\s?#]+$`)
	httpStatusPattern = regexp.MustCompile(`^(` + httpStatusTerm + `(/` + httpStatusTerm + `){0,27})$`)
	usernamePattern   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*[$]?$`)
	networkPattern    = regexp.MustCompile(`^[^\s\x00-\x1f\x7f]{1,64}$`)
	httpsZipPattern   = regexp.MustCompile(`^https://[^/?#\s@]+/([^/?#\s]*/)*[^/?#\s]*\.[Zz][Ii][Pp][^/?#\s]*([?#][^\s]*)?$`)
)

func checkFlag(s string) error {
	if s == "0" || s == "1" {
		return nil
	}
	return fmt.Errorf("expected 0 or 1, got %q", s)
}

func checkBool(s string) error {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "0", "1", "true", "false", "yes", "no", "on", "off", "enabled", "disabled":
		return nil
	default:
		return fmt.Errorf("invalid boolean %q", s)
	}
}

func checkUint(s string) error {
	if _, err := strconv.ParseUint(s, 10, 64); err != nil {
		return fmt.Errorf("expected non-negative integer, got %q", s)
	}
	return nil
}

func checkIntRange(s string, minVal, maxVal int) error {
	n, err := strconv.Atoi(s)
	if err != nil {
		return fmt.Errorf("expected integer, got %q", s)
	}
	if n < minVal || n > maxVal {
		return fmt.Errorf("value %d out of range [%d..%d]", n, minVal, maxVal)
	}
	return nil
}

func checkPort(s string) error {
	return checkIntRange(s, 1, 65535)
}

func checkPortRange(s string) error {
	if !strings.ContainsRune(s, '-') {
		return checkPort(s)
	}
	startStr, endStr, ok := strings.Cut(s, "-")
	if !ok || strings.ContainsRune(endStr, '-') {
		return fmt.Errorf("invalid port range %q", s)
	}
	start, err := strconv.Atoi(startStr)
	if err != nil || start < 1 || start > 65535 {
		return fmt.Errorf("invalid range start port in %q", s)
	}
	end, err := strconv.Atoi(endStr)
	if err != nil || end < start || end > 65535 {
		return fmt.Errorf("invalid range end port in %q", s)
	}
	return nil
}

func checkName(s string) error {
	if !namePattern.MatchString(s) {
		return fmt.Errorf("must match [-A-Za-z0-9_]{1,64}, got %q", s)
	}
	return nil
}

func checkNonEmpty(s string) error {
	if s == "" {
		return errors.New("must not be empty")
	}
	return nil
}

func checkEnum(allowed ...string) func(string) error {
	return func(s string) error {
		for _, a := range allowed {
			if s == a {
				return nil
			}
		}
		return fmt.Errorf("must be one of [%s], got %q", strings.Join(allowed, ", "), s)
	}
}

func checkNetwork(s string) error {
	if !networkPattern.MatchString(s) {
		return fmt.Errorf("invalid network interface name %q", s)
	}
	return nil
}

func checkMAC(s string) error {
	hw, err := net.ParseMAC(s)
	if err != nil || len(hw) != 6 {
		return fmt.Errorf("invalid MAC address %q", s)
	}
	return nil
}

func checkCIDR(s string) error {
	if _, err := netip.ParsePrefix(s); err != nil {
		return fmt.Errorf("invalid CIDR %q", s)
	}
	return nil
}

func checkCIDR4(s string) error {
	p, err := netip.ParsePrefix(s)
	if err != nil || !p.Addr().Is4() {
		return fmt.Errorf("invalid IPv4 CIDR %q", s)
	}
	return nil
}

func checkCIDR6(s string) error {
	p, err := netip.ParsePrefix(s)
	if err != nil || !p.Addr().Is6() {
		return fmt.Errorf("invalid IPv6 CIDR %q", s)
	}
	return nil
}

func checkIPOrCIDR(s string) error {
	if _, err := netip.ParseAddr(s); err == nil {
		return nil
	}
	if _, err := netip.ParsePrefix(s); err == nil {
		return nil
	}
	return fmt.Errorf("expected IP or CIDR, got %q", s)
}

func checkUIDOrUser(s string) error {
	if err := checkIntRange(s, 0, 65535); err == nil {
		return nil
	}
	if usernamePattern.MatchString(s) {
		return nil
	}
	return fmt.Errorf("expected UID (0..65535) or username, got %q", s)
}

func checkCron(s string) error {
	if !schedule.ValidateCron(s) {
		return fmt.Errorf("invalid cron expression %q", s)
	}
	return nil
}

func checkGitHubRepo(s string) error {
	if !githubRepoPattern.MatchString(s) {
		return fmt.Errorf("expected owner/repo, got %q", s)
	}
	return nil
}

func checkHTTPURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("expected HTTP(S) URL, got %q", s)
	}
	return nil
}

func checkHTTPSURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return fmt.Errorf("expected HTTPS URL, got %q", s)
	}
	return nil
}

func checkHTTPSZipURL(s string) error {
	if !httpsZipPattern.MatchString(s) {
		return fmt.Errorf("expected HTTPS .zip URL, got %q", s)
	}
	return nil
}

func checkAbsPath(s string) error {
	if !strings.HasPrefix(s, "/") {
		return fmt.Errorf("expected absolute path, got %q", s)
	}
	return nil
}

func checkHTTPStatus(s string) error {
	if !httpStatusPattern.MatchString(s) {
		return fmt.Errorf("invalid expected-status expression %q", s)
	}
	return nil
}

func checkNoWhitespace(s string) error {
	if s == "" || strings.ContainsAny(s, " \t\r\n") {
		return fmt.Errorf("must be non-empty without whitespace, got %q", s)
	}
	return nil
}

func checkHostOrIP(s string) error {
	if _, err := netip.ParseAddr(s); err == nil {
		return nil
	}
	if s == "" || strings.ContainsAny(s, " \t\r\n/") {
		return fmt.Errorf("invalid hostname or IP %q", s)
	}
	return nil
}

func checkSlashPair(s string) error {
	left, right, ok := strings.Cut(s, "/")
	if !ok || strings.TrimSpace(left) == "" || strings.TrimSpace(right) == "" {
		return fmt.Errorf("expected matcher/value, got %q", s)
	}
	return nil
}

func checkAuthPair(s string) error {
	if s == "" {
		return nil
	}
	user, pass, ok := strings.Cut(s, ":")
	if !ok || user == "" || pass == "" {
		return fmt.Errorf("expected username:password, got %q", s)
	}
	return nil
}
