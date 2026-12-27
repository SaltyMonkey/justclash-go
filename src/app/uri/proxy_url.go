package uri

import (
	"errors"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
)

func parseProxyURL(scheme, body string, opts Options) (Proxy, error) {
	hostport, _ := splitQuery(body)
	isHTTP := scheme == "http" || scheme == "https"

	// Standard Base64 can contain '/' before the userinfo delimiter.
	var username, password string
	if idx := strings.LastIndexByte(hostport, '@'); idx >= 0 {
		var err error
		username, password, err = parseProxyUserinfo(hostport[:idx])
		if err != nil {
			return nil, err
		}
		hostport = hostport[idx+1:]
	}
	hostport, path, _ := strings.Cut(hostport, "/")
	if path != "" && isHTTP {
		return nil, errors.New("HTTP proxy URL must not contain a path")
	}

	server, rawPort, err := parseHostPort(hostport)
	if err != nil {
		return nil, err
	}
	defaultPort := defaults.SOCKSPort
	switch scheme {
	case "http":
		defaultPort = defaults.HTTPPort
	case "https":
		defaultPort = defaults.TLSPort
	}
	port, err := normalizePort(rawPort, defaultPort)
	if err != nil {
		return nil, err
	}

	if isHTTP {
		return &HTTPProxy{
			BaseProxy: newBaseProxy("http", server, port, false, opts),
			TLS:       scheme == "https",
			Username:  username,
			Password:  password,
		}, nil
	}
	return &Socks5Proxy{
		BaseProxy:          newBaseProxy("socks5", server, port, true, opts),
		ResolveDestination: scheme == "socks5+resolve",
		Username:           username,
		Password:           password,
	}, nil
}

func parseProxyUserinfo(raw string) (string, string, error) {
	user, pass, hasPass := strings.Cut(raw, ":")
	user, err := percentDecode(user)
	if err != nil {
		return "", "", err
	}
	// Plenty of ordinary usernames pass a Base64 check. Require an actual pair.
	if !hasPass {
		if u, p, ok := strings.Cut(tryBase64Text(user), ":"); ok && u != "" {
			return u, p, nil
		}
	}
	if strings.ContainsRune(raw, '/') {
		return "", "", errors.New("unescaped slash in userinfo")
	}
	pass, err = percentDecode(pass)
	return user, pass, err
}
