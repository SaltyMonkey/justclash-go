package uri

import (
	"errors"
	"strconv"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
)

// parseShadowsocks parses ss:// URIs (SIP002, legacy base64, SS-2022) and supported plugins.
func parseShadowsocks(body string, opts Options) (*ShadowsocksProxy, error) {
	raw, query := splitQuery(body)

	var userinfo, hostport string
	var plainUserinfo bool

	if idx := strings.LastIndexByte(raw, '@'); idx >= 0 {
		userinfo = raw[:idx]
		hostport = raw[idx+1:]
		if strings.ContainsRune(userinfo, ':') {
			plainUserinfo = true
		} else {
			unescaped, err := percentDecode(userinfo)
			if err != nil {
				return nil, err
			}
			decoded, err := base64Decode(unescaped)
			if err != nil {
				return nil, err
			}
			userinfo = string(decoded)
		}
	} else {
		unescaped, err := percentDecode(raw)
		if err != nil {
			return nil, err
		}
		decodedBytes, err := base64Decode(unescaped)
		if err != nil {
			return nil, err
		}
		decoded := string(decodedBytes)
		if base, embeddedQuery, hasQuery := strings.Cut(decoded, "?"); hasQuery {
			if query == "" {
				query = embeddedQuery
			}
			decoded = base
		}
		atIdx := strings.LastIndexByte(decoded, '@')
		if atIdx < 0 {
			return nil, errors.New("missing '@' separator")
		}
		userinfo = decoded[:atIdx]
		hostport = decoded[atIdx+1:]
	}

	method, password, hasSep := strings.Cut(userinfo, ":")
	if !hasSep {
		return nil, errors.New("missing cipher/password separator")
	}

	if plainUserinfo {
		var err error
		method, err = percentDecode(method)
		if err != nil {
			return nil, err
		}
		password, err = percentDecode(password)
		if err != nil {
			return nil, err
		}
		method, password = maybeDecodePlainSSCredentials(method, password)
	}

	if method == "" || password == "" {
		return nil, errors.New("missing cipher or password")
	}
	if isUnsupportedSSCipher(method) {
		return nil, errors.New("unsupported cipher")
	}

	server, rawPort, err := parseHostPort(hostport)
	if err != nil {
		return nil, err
	}
	port, err := normalizePort(rawPort, defaults.SOCKSPort)
	if err != nil {
		return nil, err
	}

	var pluginParam, clientFingerprint, uotVersion string
	var uotEnabled bool
	for _, p := range parseQueryParams(query) {
		switch p.key {
		case "plugin":
			pluginParam = queryDecode(p.value)
		case "client-fingerprint", "clientFingerprint", "fp":
			clientFingerprint = queryDecode(p.value)
		case "uot":
			if isTruthy(p.value) {
				uotEnabled = true
			} else if p.value == "2" {
				uotEnabled = true
				if uotVersion == "" {
					uotVersion = "2"
				}
			} else {
				uotEnabled = false
			}
		case "udp-over-tcp", "udpOverTcp":
			uotEnabled = isTruthy(p.value)
		case "udp-over-tcp-version", "udpOverTcpVersion":
			if isDigits(p.value) {
				uotVersion = p.value
			}
		}
	}

	proxy := &ShadowsocksProxy{
		BaseProxy: newBaseProxy("ss", server, port, true, opts),
		Cipher:    method,
		Password:  password,
	}
	if uotEnabled {
		proxy.UDPOverTCP = true
		proxy.UDPOverTCPVersion = parseOptionalDigits(uotVersion)
	}

	if pluginParam != "" {
		applySSPlugin(proxy, pluginParam, &clientFingerprint, opts.RandomUA)
	}
	return proxy, nil
}

func isUnsupportedSSCipher(method string) bool {
	switch strings.ToLower(method) {
	case "chacha20-poly1305", "xchacha20-poly1305",
		"plain", "dummy", "rc4", "salsa20",
		"bf-cfb", "cast5-cfb", "des-cfb", "seed-cfb", "table":
		return true
	default:
		return false
	}
}

func isKnownSSCipher(method string) bool {
	if method == "none" || method == "plain" {
		return true
	}
	for _, prefix := range []string{"aes-", "chacha20-", "xchacha20-", "2022-", "rc4-", "blake3-"} {
		if strings.HasPrefix(method, prefix) {
			return true
		}
	}
	return false
}

func maybeDecodePlainSSCredentials(method, password string) (string, string) {
	if isKnownSSCipher(method) {
		return method, password
	}
	decodedMethodBytes, err := base64Decode(method)
	if err != nil {
		return method, password
	}
	decodedMethod := string(decodedMethodBytes)
	// SS-2022 PSKs are already base64 strings; keep them intact.
	if strings.HasPrefix(decodedMethod, "2022-") {
		return decodedMethod, password
	}
	for _, prefix := range []string{"aes-", "chacha20-", "xchacha20-", "rc4-", "blake3-"} {
		if strings.HasPrefix(decodedMethod, prefix) {
			if p1, p2, hasColon := strings.Cut(password, ":"); hasColon {
				d1, e1 := base64Decode(p1)
				d2, e2 := base64Decode(p2)
				if e1 == nil && e2 == nil && len(d1) > 0 && len(d2) > 0 {
					return decodedMethod, string(d1) + ":" + string(d2)
				}
				return decodedMethod, password
			}
			if d, decErr := base64Decode(password); decErr == nil && len(d) > 0 {
				return decodedMethod, string(d)
			}
			return decodedMethod, password
		}
	}
	return method, password
}

type ssPluginParams struct {
	name           string
	host           string
	password       string
	version        string
	mode           string
	username       string
	path           string
	tls            bool
	muxSet         bool
	mux            bool
	skipCertVerify bool
	nameCertVerify string
	fingerprint    string
	cert           string
	key            string
	alpn           string
}

func applySSPlugin(proxy *ShadowsocksProxy, pluginParam string, clientFingerprint *string, randomUA string) {
	name, optsPart, _ := strings.Cut(pluginParam, ";")
	switch name {
	case "obfs-local", "simple-obfs":
		name = "obfs"
	case "v2ray":
		name = "v2ray-plugin"
	case "gost":
		name = "gost-plugin"
	}

	po := ssPluginParams{name: name}
	for opt := range strings.SplitSeq(optsPart, ";") {
		if opt == "" {
			continue
		}
		k, v, hasEq := strings.Cut(opt, "=")
		if !hasEq {
			switch opt {
			case "tls":
				po.tls = true
			case "mux":
				po.muxSet = true
				po.mux = true
			case "skip-cert-verify", "allowInsecure", "insecure":
				po.skipCertVerify = true
			}
			continue
		}
		switch k {
		case "host", "obfs-host":
			po.host = v
		case "password", "shadow-tls-password", "jls-password":
			po.password = v
		case "version", "shadow-tls-version":
			po.version = v
		case "obfs", "mode", "obfs-mode":
			po.mode = strings.ToLower(v)
		case "username", "jls-username":
			po.username = v
		case "path":
			po.path = v
		case "tls":
			po.tls = isTruthy(v)
		case "mux":
			if isFalsy(v) {
				po.muxSet = true
				po.mux = false
			} else if isTruthy(v) {
				po.muxSet = true
				po.mux = true
			}
		case "skip-cert-verify", "allowInsecure", "insecure":
			po.skipCertVerify = isTruthy(v)
		case "vcn", "verifyPeerCertByName", "name-cert-verify", "nameCertVerify":
			po.nameCertVerify = v
		case "pinSHA256", "pcs":
			po.fingerprint = v
		case "fingerprint":
			if isSHA256Hex(v) {
				po.fingerprint = v
			} else if *clientFingerprint == "" {
				*clientFingerprint = v
			}
		case "client-fingerprint", "clientFingerprint", "fp":
			*clientFingerprint = v
		case "certificate":
			po.cert = v
		case "private-key", "privateKey":
			po.key = v
		case "alpn":
			po.alpn = v
		}
	}

	if (po.name == "v2ray-plugin" || po.name == "gost-plugin") && po.mode == "ws" {
		po.mode = "websocket"
	}

	switch po.name {
	case "obfs":
		mode := po.mode
		if mode == "" {
			mode = "http"
		}
		proxy.Plugin = "obfs"
		proxy.PluginOpts = &SSObfsOpts{
			Mode: mode,
			Host: po.host,
		}

	case "v2ray-plugin", "gost-plugin":
		mode := po.mode
		if mode == "" {
			mode = "websocket"
		}
		pluginOpts := &SSV2RayPluginOpts{
			Mode:           mode,
			TLS:            po.tls,
			Host:           po.host,
			Path:           po.path,
			SkipCertVerify: po.skipCertVerify,
			NameCertVerify: po.nameCertVerify,
			Fingerprint:    po.fingerprint,
			Certificate:    po.cert,
			PrivateKey:     po.key,
		}
		if po.muxSet {
			mux := po.mux
			pluginOpts.Mux = &mux
		}
		if po.mode == "" || po.mode == "websocket" {
			headers := make(map[string]any)
			if po.name == "v2ray-plugin" && randomUA != "" {
				headers["User-Agent"] = randomUA
			}
			if po.host != "" {
				headers["Host"] = po.host
			}
			if len(headers) > 0 {
				pluginOpts.Headers = headers
			}
		}
		proxy.Plugin = po.name
		proxy.PluginOpts = pluginOpts

	case "shadow-tls":
		ver := 2
		if isDigits(po.version) {
			if n, convErr := strconv.Atoi(po.version); convErr == nil {
				ver = n
			}
		}
		proxy.Plugin = "shadow-tls"
		proxy.PluginOpts = &SSShadowTLSOpts{
			Version:  ver,
			Host:     po.host,
			Password: po.password,
			ALPN:     splitCSV(po.alpn),
		}
		proxy.ClientFingerprint = *clientFingerprint

	case "jls":
		proxy.Plugin = "jls"
		proxy.PluginOpts = &SSJLSOpts{
			Host:     po.host,
			Username: po.username,
			Password: po.password,
		}
		proxy.ClientFingerprint = *clientFingerprint
	}
}
