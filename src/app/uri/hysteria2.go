package uri

import (
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
)

// parseHysteria2 parses hysteria2:// and hy2:// URIs.
func parseHysteria2(body string, opts Options) (*Hysteria2Proxy, error) {
	raw, query := splitQuery(body)

	var password string
	hostport := raw
	if idx := strings.LastIndexByte(raw, '@'); idx >= 0 {
		userinfo := raw[:idx]
		hostport = raw[idx+1:]
		var err error
		password, err = percentDecode(userinfo)
		if err != nil {
			return nil, err
		}
	}

	server, rawPort, err := parseHostPort(hostport)
	if err != nil {
		return nil, err
	}

	var ports string
	if strings.ContainsAny(rawPort, ",-") {
		ports = rawPort
		if idx := strings.IndexAny(rawPort, ",-"); idx >= 0 {
			rawPort = rawPort[:idx]
		}
	}
	port, err := normalizePort(rawPort, defaults.TLSPort)
	if err != nil {
		return nil, err
	}

	var (
		sni, obfs, obfsPassword, obfsMin, obfsMax, bbrProfile string
		up, down, alpn, pinSHA256, ech, handshakeTimeout      string
		hopInterval, nameCertVerify                           string
		insecure                                              bool
	)
	for _, p := range parseQueryParams(query) {
		switch p.key {
		case "sni":
			sni = queryDecode(p.value)
		case "insecure", "allowInsecure", "skip-cert-verify", "skipCertVerify":
			if isTruthy(p.value) {
				insecure = true
			}
		case "obfs":
			obfs = queryDecode(p.value)
		case "obfs-password", "obfsPassword":
			obfsPassword, err = percentDecode(p.value)
			if err != nil {
				return nil, err
			}
		case "obfs-min-packet-size", "obfs-min", "obfsMinPacketSize", "obfsMin":
			obfsMin = p.value
		case "obfs-max-packet-size", "obfs-max", "obfsMaxPacketSize", "obfsMax":
			obfsMax = p.value
		case "bbr-profile", "bbrProfile", "bbr":
			bbrProfile = queryDecode(p.value)
		case "up", "upmbps":
			up = queryDecode(p.value)
		case "down", "downmbps":
			down = queryDecode(p.value)
		case "ports", "mport":
			ports = queryDecode(p.value)
		case "hop-interval", "hop_interval", "hopInterval":
			hopInterval = queryDecode(p.value)
		case "handshake-timeout", "handshakeTimeout":
			handshakeTimeout = p.value
		case "alpn":
			alpn = queryDecode(p.value)
		case "pinSHA256", "pcs":
			pinSHA256 = queryDecode(p.value)
		case "fingerprint":
			decoded := queryDecode(p.value)
			if isSHA256Hex(decoded) {
				pinSHA256 = decoded
			}
		case "ech":
			ech, err = percentDecode(p.value)
			if err != nil {
				return nil, err
			}
		case "vcn", "verifyPeerCertByName", "name-cert-verify", "nameCertVerify":
			nameCertVerify = queryDecode(p.value)
		}
	}
	if err := checkNoControlChars(sni, alpn, pinSHA256, nameCertVerify); err != nil {
		return nil, err
	}

	proxy := &Hysteria2Proxy{
		BaseProxy:        newBaseProxy("hysteria2", server, port, true, opts),
		Password:         password,
		SNI:              sni,
		SkipCertVerify:   insecure,
		NameCertVerify:   nameCertVerify,
		Up:               parseNumberOrString(up),
		Down:             parseNumberOrString(down),
		BBRProfile:       bbrProfile,
		Ports:            ports,
		HopInterval:      parseNumberOrString(hopInterval),
		ALPN:             splitCSV(alpn),
		Fingerprint:      pinSHA256,
		HandshakeTimeout: parseOptionalDigits(handshakeTimeout),
	}
	if obfs != "" && obfs != "none" {
		proxy.Obfs = obfs
		proxy.ObfsPassword = obfsPassword
		proxy.ObfsMinPacketSize = parseOptionalDigits(obfsMin)
		proxy.ObfsMaxPacketSize = parseOptionalDigits(obfsMax)
	}
	if ech != "" {
		proxy.ECHOpts = &ECHOpts{
			Enable: true,
			Config: ech,
		}
	}
	return proxy, nil
}
