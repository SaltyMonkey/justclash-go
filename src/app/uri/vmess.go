package uri

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
)

// parseVMess parses both legacy base64-JSON and VMessAEAD vmess:// URIs.
func parseVMess(body string, opts Options) (*VMessProxy, error) {
	alterID := 0

	bodyAuthority, _ := splitQuery(body)
	if !strings.ContainsRune(bodyAuthority, '@') {
		var err error
		alterID, body, err = normalizeLegacyVMess(body, defaults.TLSPort)
		if err != nil {
			return nil, err
		}
	}

	authority, query := splitQuery(body)
	idx := strings.IndexByte(authority, '@')
	if idx < 0 {
		return nil, errors.New("missing userinfo")
	}

	rawUserinfo := authority[:idx]
	uuid, err := percentDecode(rawUserinfo)
	if err != nil || uuid == "" || strings.Contains(rawUserinfo, "://") || strings.Contains(uuid, "://") {
		return nil, errors.New("missing or invalid UUID")
	}

	server, rawPort, err := parseHostPort(authority[idx+1:])
	if err != nil {
		return nil, err
	}
	port, err := normalizePort(rawPort, defaults.TLSPort)
	if err != nil {
		return nil, err
	}

	q, err := parseXrayQuery("vmess", query)
	if err != nil {
		return nil, err
	}
	netType := q.network
	cipher := "auto"
	supportMLKEM := true
	var (
		sec, sni, fp, alpn, penc, ech, path, wsED, wsEH string
		sn, grpcUA, grpcPingInterval                    string
		transportHost, headerType, httpMethod           string
		pinSHA256, nameCertVerify, cert, privKey        string
		pbk, sid, spx                                   string
		tfo, insecure                                   bool
		wrappers                                        tlsWrapperParams
	)

	for _, p := range q.params {
		switch p.key {
		case "headerType":
			headerType = strings.ToLower(p.value)
		case "method":
			httpMethod = queryDecode(p.value)
		case "security":
			sec = strings.ToLower(queryDecode(p.value))
		case "encryption", "cipher":
			decoded, decErr := percentDecode(p.value)
			if decErr != nil {
				return nil, errors.New("invalid encryption encoding")
			}
			if decoded != "" {
				cipher = decoded
			}
		case "sni":
			sni = queryDecode(p.value)
		case "host":
			transportHost = queryDecode(p.value)
		case "fp", "client-fingerprint", "clientFingerprint":
			fp = queryDecode(p.value)
		case "alpn":
			alpn = queryDecode(p.value)
		case "tfo":
			if isTruthy(p.value) {
				tfo = true
			}
		case "insecure", "allowInsecure", "skip-cert-verify", "skipCertVerify":
			if isTruthy(p.value) {
				insecure = true
			}
		case "pbk", "public-key":
			pbk, err = percentDecode(p.value)
			if err != nil {
				return nil, errors.New("invalid public key encoding")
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
		case "certificate":
			cert, err = percentDecode(p.value)
			if err != nil {
				return nil, err
			}
		case "privateKey", "private-key":
			privKey, err = percentDecode(p.value)
			if err != nil {
				return nil, err
			}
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
		case "path":
			path = queryDecode(p.value)
		case "ed":
			if isDigits(p.value) {
				wsED = p.value
			}
		case "eh":
			wsEH = queryDecode(p.value)
		case "serviceName", "service-name":
			sn = queryDecode(p.value)
		case "grpc-user-agent", "grpcUserAgent":
			grpcUA = queryDecode(p.value)
		case "ping-interval", "pingInterval":
			if isDigits(p.value) {
				grpcPingInterval = p.value
			} else {
				grpcPingInterval = ""
			}
		case "packetEncoding", "packet-encoding":
			penc = strings.ToLower(p.value)
		case "ech":
			ech, err = percentDecode(p.value)
			if err != nil {
				return nil, err
			}
		}
	}

	if err := validateSecurity(sec, pbk); err != nil {
		return nil, err
	}
	if err := wrappers.validateSecurityModes(sec, netType); err != nil {
		return nil, err
	}

	if netType == "tcp" && headerType == "http" {
		netType = "http"
	} else if netType == "http" {
		netType = "h2"
	}

	if netType == "ws" {
		wsED, wsEH, path = parseWSEarlyData(path, wsED, wsEH)
	}
	if err := checkNoControlChars(sni, transportHost, path, wsEH, sn, grpcUA, httpMethod, alpn, pinSHA256, nameCertVerify, fp); err != nil {
		return nil, err
	}
	path = leadingSlash(path)

	tlsServerName := sni
	if tlsServerName == "" && netType == "ws" && transportHost != "" {
		tlsServerName = transportHost
	}
	if netType == "grpc" && sn == "" {
		sn = "/"
	}

	packetAddr, xudp := resolvePacketEncoding(penc)
	proxy := &VMessProxy{
		BaseProxy:  newBaseProxy("vmess", server, port, true, opts),
		UUID:       uuid,
		AlterID:    alterID,
		Cipher:     cipher,
		Network:    netType,
		PacketAddr: packetAddr,
		XUDP:       xudp,
		TFO:        tfo,
	}

	if sec == "tls" || sec == "reality" || wrappers.hasAny() {
		proxy.TLS = true
		proxy.ServerName = tlsServerName
		proxy.SkipCertVerify = insecure
		proxy.NameCertVerify = nameCertVerify
		proxy.Fingerprint = pinSHA256
		proxy.Certificate = cert
		proxy.PrivateKey = privKey
		if fp != "" {
			proxy.ClientFingerprint = fp
		} else {
			proxy.ClientFingerprint = "random"
		}
		proxy.ALPN = splitCSV(alpn)
		proxy.TLSWrappers = wrappers.build()
	}

	if sec == "reality" {
		proxy.RealityOpts = buildRealityOpts(pbk, sid, spx, supportMLKEM)
	}
	if ech != "" {
		proxy.ECHOpts = &ECHOpts{
			Enable: true,
			Config: ech,
		}
	}

	switch netType {
	case "ws":
		proxy.WSOpts = buildWSOpts(path, transportHost, opts.RandomUA, wsED, wsEH, q.httpUpgrade, nil)
	case "grpc":
		proxy.GRPCOpts = buildGRPCOpts(sn, grpcUA, grpcPingInterval)
	case "h2":
		proxy.H2Opts = &H2Opts{
			Path: path,
			Host: splitCSV(transportHost),
		}
	case "http":
		httpOpts := &HTTPOpts{
			Path:   []string{path},
			Method: httpMethod,
		}
		if hosts := splitCSV(transportHost); len(hosts) > 0 {
			httpOpts.Headers = map[string][]string{"Host": hosts}
		}
		proxy.HTTPOpts = httpOpts
	}
	return proxy, nil
}

func normalizeLegacyVMess(encoded string, defaultPort int) (alterID int, normalizedURI string, err error) {
	decoded, err := base64Decode(encoded)
	if err != nil {
		return 0, "", fmt.Errorf("legacy profile: %w", err)
	}
	profile, err := jsonutil.DecodeObject(decoded)
	if err != nil {
		return 0, "", errors.New("legacy profile: invalid JSON object")
	}

	add, ok := profile["add"].(string)
	if !ok || add == "" {
		return 0, "", errors.New("legacy profile: missing address")
	}
	id, ok := profile["id"].(string)
	if !ok || id == "" {
		return 0, "", errors.New("legacy profile: missing UUID")
	}

	port := defaultPort
	if rawPort, exists := profile["port"]; exists && rawPort != nil && fmt.Sprint(rawPort) != "" {
		port, err = parseJSONPort(rawPort)
		if err != nil {
			return 0, "", fmt.Errorf("legacy profile: invalid port: %w", err)
		}
	}

	if rawAID, exists := profile["aid"]; exists && rawAID != nil && fmt.Sprint(rawAID) != "" {
		n, convErr := strconv.Atoi(strings.TrimSpace(fmt.Sprint(rawAID)))
		if convErr != nil || n < 0 {
			return 0, "", errors.New("legacy profile: invalid alter ID")
		}
		alterID = n
	}

	netType := "tcp"
	if n, ok := profile["net"].(string); ok && n != "" {
		netType = strings.ToLower(n)
	}

	values := url.Values{}
	values.Set("type", netType)
	for _, key := range []string{"pqv", "mldsa65Verify"} {
		setQueryFromProfile(values, key, profile[key])
	}
	for _, key := range []string{"fm", "finalmask"} {
		if err := validateFinalMask(profile[key]); err != nil {
			return 0, "", err
		}
	}
	setQueryFromProfile(values, "headerType", profile["type"])
	setQueryFromProfile(values, "security", profile["tls"])
	setQueryFromProfile(values, "pbk", profile["pbk"])
	setQueryFromProfile(values, "sid", profile["sid"])
	setQueryFromProfile(values, "spx", profile["spx"])
	setQueryFromProfile(values, "encryption", profile["scy"])
	setQueryFromProfile(values, "host", profile["host"])
	if netType == "grpc" {
		// Legacy exporters also use the header type field for the gRPC mode.
		if profile["type"] == "multi" || profile["type"] == "guna" || profile["multiMode"] == true {
			return 0, "", errors.New("unsupported gRPC mode")
		}
		setQueryFromProfile(values, "mode", profile["mode"])
		if sn := profile["serviceName"]; sn != nil && fmt.Sprint(sn) != "" {
			setQueryFromProfile(values, "serviceName", sn)
		} else {
			setQueryFromProfile(values, "serviceName", profile["path"])
		}
	} else {
		setQueryFromProfile(values, "path", profile["path"])
	}
	setQueryFromProfile(values, "sni", profile["sni"])
	setQueryFromProfile(values, "fp", profile["fp"])
	if alpnArr, ok := profile["alpn"].([]any); ok {
		var parts []string
		for _, item := range alpnArr {
			if s, isStr := item.(string); isStr && s != "" {
				parts = append(parts, s)
			}
		}
		if len(parts) > 0 {
			values.Set("alpn", strings.Join(parts, ","))
		}
	} else {
		setQueryFromProfile(values, "alpn", profile["alpn"])
	}
	for _, key := range []string{
		"allowInsecure", "insecure", "skip-cert-verify", "skipCertVerify",
		"pinSHA256", "pcs",
		"vcn", "verifyPeerCertByName", "name-cert-verify", "nameCertVerify",
	} {
		setQueryFromProfile(values, key, profile[key])
	}
	setQueryFromProfile(values, "packetEncoding", profile["packetEncoding"])

	host := strings.TrimSuffix(strings.TrimPrefix(add, "["), "]")
	if strings.ContainsRune(host, ':') {
		host = "[" + host + "]"
	} else {
		host = url.PathEscape(host)
	}
	normalizedURI = fmt.Sprintf("%s@%s:%d?%s", url.PathEscape(id), host, port, values.Encode())
	return alterID, normalizedURI, nil
}

func setQueryFromProfile(values url.Values, key string, raw any) {
	if raw == nil {
		return
	}
	s := fmt.Sprint(raw)
	if s != "" {
		values.Set(key, s)
	}
}
