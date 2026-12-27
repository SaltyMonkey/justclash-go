package uri

import (
	"errors"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
)

// parseTrojan parses a trojan:// URI into a Mihomo trojan outbound struct.
func parseTrojan(body string, opts Options) (*TrojanProxy, error) {
	raw, query := splitQuery(body)

	idx := strings.LastIndexByte(raw, '@')
	if idx < 0 {
		return nil, errors.New("missing userinfo")
	}
	password, err := percentDecode(raw[:idx])
	if err != nil || password == "" {
		return nil, errors.New("missing or invalid password")
	}
	hostport := raw[idx+1:]

	server, rawPort, err := parseHostPort(hostport)
	if err != nil {
		return nil, err
	}
	port, err := normalizePort(rawPort, defaults.TLSPort)
	if err != nil {
		return nil, err
	}

	q, err := parseXrayQuery("trojan", query)
	if err != nil {
		return nil, err
	}
	netType := q.network
	supportMLKEM := true
	var (
		sni, fp, alpn, wsPath, wsHost, wsED, wsEH string
		grpcService, grpcUA, grpcPingInterval     string
		security, pbk, sid, spx, ech, flow        string
		pinSHA256, nameCertVerify                 string
		insecure                                  bool
		wrappers                                  tlsWrapperParams
	)

	for _, p := range q.params {
		switch p.key {
		case "sni":
			sni = queryDecode(p.value)
		case "insecure", "allowInsecure", "skip-cert-verify", "skipCertVerify":
			if isTruthy(p.value) {
				insecure = true
			}
		case "security":
			security = strings.ToLower(queryDecode(p.value))
		case "pbk", "public-key":
			pbk, err = percentDecode(p.value)
			if err != nil {
				return nil, errors.New("invalid public key encoding")
			}
		case "support-x25519mlkem768", "x25519mlkem768", "support-x25519-mlkem768":
			if isFalsy(p.value) {
				supportMLKEM = false
			} else if isTruthy(p.value) {
				supportMLKEM = true
			}
		case "sid", "short-id":
			sid, err = percentDecode(p.value)
			if err != nil {
				return nil, err
			}
		case "spx":
			spx = queryDecode(p.value)
		case "flow":
			flow = strings.ToLower(queryDecode(p.value))
			if flow == "none" {
				flow = ""
			}
		case "pinSHA256", "pcs":
			pinSHA256 = queryDecode(p.value)
		case "fingerprint":
			decoded := queryDecode(p.value)
			if isSHA256Hex(decoded) {
				pinSHA256 = decoded
			} else if fp == "" {
				fp = decoded
			}
		case "vcn", "verifyPeerCertByName", "name-cert-verify", "nameCertVerify":
			nameCertVerify = queryDecode(p.value)
		case "shadow-tls-password", "shadowTlsPassword":
			wrappers.shadowTLSPassword, err = percentDecode(p.value)
			if err != nil {
				return nil, err
			}
		case "shadow-tls-version", "shadowTlsVersion":
			wrappers.shadowTLSVersion = p.value
		case "restls-password", "restlsPassword":
			wrappers.restlsPassword, err = percentDecode(p.value)
			if err != nil {
				return nil, err
			}
		case "restls-version-hint", "restlsVersionHint", "restlsVersion":
			wrappers.restlsVersionHint = p.value
		case "restls-script", "restlsScript":
			wrappers.restlsScript, err = percentDecode(p.value)
			if err != nil {
				return nil, err
			}
		case "jls-username", "jlsUsername", "jlsUser":
			wrappers.jlsUsername, err = percentDecode(p.value)
			if err != nil {
				return nil, err
			}
		case "jls-password", "jlsPassword":
			wrappers.jlsPassword, err = percentDecode(p.value)
			if err != nil {
				return nil, err
			}
		case "ech":
			ech, err = percentDecode(p.value)
			if err != nil {
				return nil, err
			}
		case "fp", "client-fingerprint", "clientFingerprint":
			fp = queryDecode(p.value)
		case "alpn":
			alpn = queryDecode(p.value)
		case "path":
			wsPath = queryDecode(p.value)
		case "ed":
			if isDigits(p.value) {
				wsED = p.value
			}
		case "eh":
			wsEH = queryDecode(p.value)
		case "host":
			wsHost = queryDecode(p.value)
		case "serviceName", "service-name":
			grpcService = queryDecode(p.value)
		case "grpc-user-agent", "grpcUserAgent":
			grpcUA = queryDecode(p.value)
		case "ping-interval", "pingInterval":
			if isDigits(p.value) {
				grpcPingInterval = p.value
			} else {
				grpcPingInterval = ""
			}
		}
	}

	if err := validateSecurity(security, pbk); err != nil {
		return nil, err
	}
	if err := wrappers.validateSecurityModes(security, netType); err != nil {
		return nil, err
	}

	if netType == "ws" {
		wsED, wsEH, wsPath = parseWSEarlyData(wsPath, wsED, wsEH)
	}
	if err := checkNoControlChars(sni, wsHost, wsPath, wsEH, grpcService, grpcUA, alpn, pinSHA256, nameCertVerify, fp); err != nil {
		return nil, err
	}
	if wsPath != "" {
		wsPath = leadingSlash(wsPath)
	} else {
		wsPath = "/"
	}
	if netType == "grpc" && grpcService == "" {
		grpcService = "/"
	}

	proxy := &TrojanProxy{
		BaseProxy: newBaseProxy("trojan", server, port, true, opts),
		Password:  password,
		Network:   netType,
	}

	switch netType {
	case "ws":
		proxy.WSOpts = buildWSOpts(wsPath, wsHost, opts.RandomUA, wsED, wsEH, q.httpUpgrade, nil)
	case "grpc":
		proxy.GRPCOpts = buildGRPCOpts(grpcService, grpcUA, grpcPingInterval)
	}

	if security == "none" && !wrappers.hasAny() {
		proxy.TLS = false
	} else {
		proxy.TLS = true
		proxy.SNI = sni
		proxy.SkipCertVerify = insecure
		proxy.NameCertVerify = nameCertVerify
		proxy.Fingerprint = pinSHA256
		if flow != "" && netType != "ws" && netType != "grpc" {
			proxy.Flow = flow
		}
		if fp != "" {
			proxy.ClientFingerprint = fp
		} else {
			proxy.ClientFingerprint = "random"
		}
		proxy.ALPN = splitCSV(alpn)
		if ech != "" {
			proxy.ECHOpts = &ECHOpts{
				Enable: true,
				Config: ech,
			}
		}
		proxy.TLSWrappers = wrappers.build()
	}

	if security == "reality" {
		proxy.RealityOpts = buildRealityOpts(pbk, sid, spx, supportMLKEM)
	}
	return proxy, nil
}
