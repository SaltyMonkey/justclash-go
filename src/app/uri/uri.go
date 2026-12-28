package uri

import (
	"errors"
	"fmt"
	"strings"
)

const maxURILength = 8192

// Options provides common proxy metadata when parsing a proxy URI.
type Options struct {
	Name          string
	DialerProxy   string
	InterfaceName string
	RoutingMark   uint32
	IPVersion     string
	RandomUA      string
	Warn          func(string) // Optional diagnostics for usable but lossy imports.
}

// Parse parses a supported proxy URI into a typed Mihomo outbound struct.
func Parse(rawLink string, opts Options) (Proxy, error) {
	link := strings.TrimSpace(rawLink)
	if link == "" {
		return nil, errors.New("proxy URI is empty")
	}
	if len(link) > maxURILength {
		return nil, errors.New("proxy URI is too long")
	}
	if hasControlChars(link) {
		return nil, errors.New("proxy URI contains control characters")
	}
	scheme, body, ok := strings.Cut(link, "://")
	if !ok || scheme == "" {
		return nil, errors.New("missing proxy URI scheme")
	}
	scheme = strings.ToLower(scheme)
	body, _, _ = strings.Cut(body, "#")

	var (
		proxy Proxy
		err   error
	)
	switch scheme {
	case "direct":
		if !strings.EqualFold(link, "direct://") {
			return nil, errors.New("direct: link must be exactly direct://")
		}
		return parseDirect(opts), nil
	case "socks", "socks5", "socks5h", "socks5+resolve", "http", "https":
		proxy, err = parseProxyURL(scheme, body, opts)
	case "sudoku", "tsudoku":
		proxy, err = parseSudoku(scheme, body, opts)
	case "ssh":
		proxy, err = parseSSH(body, opts)
	case "mierus":
		proxy, err = parseMieru(body, opts)
	case "hysteria2", "hy2":
		proxy, err = parseHysteria2(body, opts)
	case "trojan":
		proxy, err = parseTrojan(body, opts)
	case "ss":
		proxy, err = parseShadowsocks(body, opts)
	case "vmess":
		proxy, err = parseVMess(body, opts)
	case "vless":
		proxy, err = parseVLESS(body, opts)
	default:
		return nil, errors.New("unsupported proxy URI scheme")
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", scheme, err)
	}
	return proxy, nil
}
