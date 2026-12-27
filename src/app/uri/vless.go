package uri

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
)

// parseVLESS parses a vless:// URI into a Mihomo vless outbound struct.
func parseVLESS(body string, opts Options) (*VLESSProxy, error) {
	raw, query := splitQuery(body)

	idx := strings.IndexByte(raw, '@')
	if idx < 0 {
		return nil, errors.New("missing userinfo")
	}
	uuid, err := percentDecode(raw[:idx])
	if err != nil || uuid == "" {
		return nil, errors.New("missing or invalid UUID")
	}

	server, rawPort, err := parseVLESSHostPort(raw[idx+1:])
	if err != nil {
		return nil, err
	}
	port, err := normalizePort(rawPort, defaults.TLSPort)
	if err != nil {
		return nil, err
	}

	q, err := parseXrayQuery("vless", query)
	if err != nil {
		return nil, err
	}
	netType := q.network
	encryption := "none"
	supportMLKEM := true
	var (
		sec, sni, fp, alpn, flow, penc, ech, path, wsED, wsEH string
		pbk, sid, spx, sn, grpcUA, grpcPingInterval           string
		transportHost, headerType, httpMethod                 string
		xhttpExtraRaw                                         string
		pinSHA256, nameCertVerify, cert, privKey              string
		tfo, insecure                                         bool
		wrappers                                              tlsWrapperParams
	)

	for _, p := range q.params {
		switch p.key {
		case "headerType":
			headerType = strings.ToLower(p.value)
		case "method":
			httpMethod = queryDecode(p.value)
		case "security":
			sec = strings.ToLower(queryDecode(p.value))
		case "encryption":
			decoded, decErr := percentDecode(p.value)
			if decErr != nil {
				return nil, errors.New("invalid encryption encoding")
			}
			if decoded != "" {
				encryption = decoded
			}
		case "sni":
			sni = queryDecode(p.value)
		case "host":
			transportHost = queryDecode(p.value)
		case "fp", "client-fingerprint", "clientFingerprint":
			fp = queryDecode(p.value)
		case "alpn":
			alpn = queryDecode(p.value)
		case "flow":
			flow = strings.ToLower(queryDecode(p.value))
			if flow == "none" {
				flow = ""
			}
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
		case "extra":
			xhttpExtraRaw = p.value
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
	if path != "" {
		path = leadingSlash(path)
	}

	tlsServerName := sni
	if tlsServerName == "" && netType == "ws" && transportHost != "" {
		tlsServerName = transportHost
	}
	if netType == "grpc" && sn == "" {
		sn = "/"
	}

	if netType != "xhttp" && path == "" {
		path = "/"
	}

	packetAddr, xudp := resolvePacketEncoding(penc)
	proxy := &VLESSProxy{
		BaseProxy:  newBaseProxy("vless", server, port, true, opts),
		UUID:       uuid,
		Encryption: encryption,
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
	if netType == "tcp" && flow != "" {
		switch flow {
		case "xtls-rprx-vision", "xtls-rprx-vision-udp443":
			proxy.Flow = flow
		default:
			return nil, errors.New("unsupported flow")
		}
	}

	switch netType {
	case "ws":
		// WebSocket only borrows optional headers from extra.
		extra, _ := parseXHTTPExtra(xhttpExtraRaw)
		extraHeaders, _ := extra["headers"].(map[string]any)
		if err := checkHeaderMapControlChars(extraHeaders); err != nil {
			return nil, err
		}
		proxy.WSOpts = buildWSOpts(path, transportHost, opts.RandomUA, wsED, wsEH, q.httpUpgrade, extraHeaders)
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
	case "xhttp":
		proxy.XHTTPOpts, err = buildXHTTPOpts(path, transportHost, q.mode, xhttpExtraRaw, proxy.RealityOpts != nil)
		if err != nil {
			return nil, fmt.Errorf("xhttp: %w", err)
		}
	}

	return proxy, nil
}

func parseVLESSHostPort(raw string) (string, string, error) {
	host, port, err := parseHostPort(raw)
	if err != nil || port != "" || strings.ContainsAny(host, ".:") {
		return host, port, err
	}
	// Some exporters wrap the entire host:port in Base64.
	address := tryBase64Text(host)
	if !strings.ContainsRune(address, ':') {
		return host, port, nil
	}
	if strings.ContainsAny(address, "/?#@%") || strings.IndexFunc(address, unicode.IsSpace) >= 0 {
		return "", "", errors.New("invalid encoded address")
	}
	host, port, err = parseHostPort(address)
	if err == nil && port == "" {
		return "", "", errors.New("missing port in encoded address")
	}
	return host, port, err
}

func parseXHTTPExtra(raw string) (map[string]any, error) {
	if raw == "" {
		return nil, nil
	}
	decoded, err := percentDecode(raw)
	if err == nil {
		if decoded == "null" {
			return nil, nil
		}
		if obj, err := jsonutil.DecodeObject([]byte(decoded)); err == nil {
			return obj, nil
		}
		// A literal '+' wins unless only form-style decoding gives valid JSON.
		if strings.ContainsRune(raw, '+') {
			if obj, err := jsonutil.DecodeObject([]byte(queryDecode(raw))); err == nil {
				return obj, nil
			}
		}
	}
	return nil, errors.New("invalid extra JSON")
}

func buildXHTTPOpts(path, host, mode, rawExtra string, parentReality bool) (*XHTTPOpts, error) {
	extra, err := parseXHTTPExtra(rawExtra)
	if err != nil {
		return nil, err
	}
	if mode == "" && extra["mode"] != nil {
		var ok bool
		mode, ok = extra["mode"].(string)
		if !ok {
			return nil, errors.New("unsupported mode")
		}
	}
	switch mode {
	case "", "auto", "stream-one", "stream-up", "packet-up":
	default:
		return nil, errors.New("unsupported mode")
	}

	opts := &XHTTPOpts{Mode: mode}
	if raw := extra["downloadSettings"]; raw != nil {
		if mode == "stream-one" {
			return nil, errors.New("stream-one cannot be combined with downloadSettings")
		}
		opts.DownloadSettings, err = buildXHTTPDownloadSettings(raw, parentReality)
		if err != nil {
			return nil, fmt.Errorf("downloadSettings: %w", err)
		}
	}

	if path != "" {
		opts.Path = path
	} else if ep := asNonEmptyString(extra["path"]); ep != "" {
		opts.Path = ep
	} else {
		opts.Path = "/"
	}

	if host != "" {
		opts.Host = host
	} else if eh := asNonEmptyString(extra["host"]); eh != "" {
		opts.Host = eh
	}

	if headers, ok := extra["headers"].(map[string]any); ok && len(headers) > 0 {
		if err := checkHeaderMapControlChars(headers); err != nil {
			return nil, err
		}
		opts.Headers = headers
	}

	applyXHTTPExtraFields(opts, []map[string]any{extra})
	opts.MaxReceiveBufferPerStream = xhttpReceiveBuffer(extra)
	opts.ReuseSettings = firstReuseSettings(extra["xmux"], extra["reuse-settings"], extra["reuseSettings"])
	return opts, nil
}

func applyXHTTPExtraFields(dst *XHTTPOpts, objs []map[string]any) {
	if v, ok := firstNonNil(objs, "noGRPCHeader", "no-grpc-header"); ok {
		dst.NoGRPCHeader = v
	}
	dst.XPaddingBytes = firstStr(objs, "xPaddingBytes", "x-padding-bytes")
	dst.SCMaxEachPostBytes = firstStr(objs, "scMaxEachPostBytes", "sc-max-each-post-bytes")
	dst.SCMinPostsIntervalMs = firstStr(objs, "scMinPostsIntervalMs", "sc-min-posts-interval-ms")
	dst.SessionPlacement = firstRawStr(objs, "sessionIDPlacement", "sessionPlacement", "session-placement")
	dst.SessionKey = firstRawStr(objs, "sessionIDKey", "sessionKey", "session-key")
	dst.SessionTable = firstRawStr(objs, "sessionIDTable", "session-table")
	dst.SessionLength = firstStr(objs, "sessionIDLength", "session-length")
	if v, ok := firstNonNil(objs, "xPaddingObfsMode", "x-padding-obfs-mode"); ok {
		dst.XPaddingObfsMode = v
	}
	dst.XPaddingKey = firstRawStr(objs, "xPaddingKey", "x-padding-key")
	dst.XPaddingHeader = firstRawStr(objs, "xPaddingHeader", "x-padding-header")
	dst.XPaddingPlacement = firstRawStr(objs, "xPaddingPlacement", "x-padding-placement")
	dst.XPaddingMethod = firstRawStr(objs, "xPaddingMethod", "x-padding-method")
	if obfs, ok := dst.XPaddingObfsMode.(bool); ok && obfs {
		// Apply Xray-core obfuscated padding defaults so current Mihomo builds
		// do not omit padding until https://github.com/MetaCubeX/mihomo/pull/3645 is merged.
		if dst.XPaddingPlacement == "" {
			dst.XPaddingPlacement = "queryInHeader"
		}
		if dst.XPaddingKey == "" {
			dst.XPaddingKey = "x_padding"
		}
		if dst.XPaddingHeader == "" {
			dst.XPaddingHeader = "X-Padding"
		}
		if dst.XPaddingMethod == "" {
			dst.XPaddingMethod = "repeat-x"
		}
	}
	dst.UplinkHTTPMethod = firstRawStr(objs, "uplinkHTTPMethod", "uplinkHttpMethod", "uplink-http-method")
	dst.SeqPlacement = firstRawStr(objs, "seqIDPlacement", "seqPlacement", "seq-placement")
	dst.SeqKey = firstRawStr(objs, "seqIDKey", "seqKey", "seq-key")
	dst.UplinkDataPlacement = firstRawStr(objs, "uplinkDataPlacement", "uplink-data-placement")
	dst.UplinkDataKey = firstRawStr(objs, "uplinkDataKey", "uplink-data-key")
	dst.UplinkChunkSize = firstStr(objs, "uplinkChunkSize", "uplink-chunk-size")
}

func buildXHTTPDownloadSettings(raw any, parentReality bool) (*XHTTPDownloadSettings, error) {
	ds, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("expected an object")
	}
	if network := ds["network"]; network != nil && network != "" && network != "xhttp" && network != "splithttp" {
		return nil, errUnsupportedTransport
	}
	if err := validateFinalMask(ds["finalmask"]); err != nil {
		return nil, err
	}
	dx, _ := ds["xhttpSettings"].(map[string]any)
	var dxe map[string]any
	if dx != nil {
		dxe, _ = dx["extra"].(map[string]any)
	}

	dsec, ok := ds["security"].(string)
	if !ok && ds["security"] != nil {
		return nil, errors.New("unsupported security mode")
	}
	dsec = strings.ToLower(dsec)
	dtlsEnabled := dsec == "tls" || dsec == "reality"

	var dtls, dreal map[string]any
	if dtlsEnabled || dsec == "" {
		dtls, _ = ds["tlsSettings"].(map[string]any)
	}
	reality, _ := ds["realitySettings"].(map[string]any)
	if pqv := reality["mldsa65Verify"]; pqv != nil && pqv != "" {
		return nil, errUnsupportedPQV
	}
	if dsec == "reality" {
		dreal = reality
	}
	pbk := firstRawStr([]map[string]any{dreal}, "password", "publicKey")
	if err := validateSecurity(dsec, pbk); err != nil {
		return nil, err
	}

	var out XHTTPDownloadSettings
	var populated bool

	if p := firstRawStr([]map[string]any{dx}, "path"); p != "" {
		out.Path = p
		populated = true
	}
	if h := firstRawStr([]map[string]any{dx}, "host"); h != "" {
		out.Host = h
		populated = true
	}
	if headers := firstObj([]map[string]any{dxe, dx}, "headers"); len(headers) > 0 {
		out.Headers = headers
		populated = true
	}
	if reuse := firstReuseSettings(
		mapField(dxe, "xmux"),
		mapField(dxe, "reuse-settings"),
		mapField(dxe, "reuseSettings"),
		mapField(dx, "xmux"),
		mapField(dx, "reuse-settings"),
		mapField(dx, "reuseSettings"),
	); reuse != nil {
		out.ReuseSettings = reuse
		populated = true
	}
	if addr := firstRawStr([]map[string]any{ds}, "address"); addr != "" {
		out.Server = addr
		populated = true
	}
	if port, err := parseJSONPort(ds["port"]); err == nil {
		out.Port = port
		populated = true
	}
	// Mihomo inherits omitted settings. An explicit false must survive JSON encoding.
	if dtlsEnabled || dsec == "none" {
		out.TLS = &dtlsEnabled
		if parentReality && dsec != "reality" {
			// A nil pointer would quietly bring the parent's REALITY settings back.
			out.RealityOpts = &RealityOpts{}
		}
		populated = true
	}
	if dtls != nil {
		if err := applyDownloadTLS(&out, dtls); err != nil {
			return nil, fmt.Errorf("tlsSettings: %w", err)
		}
		populated = populated || len(out.ALPN) > 0 || out.SkipCertVerify != nil ||
			out.NameCertVerify != "" || out.Fingerprint != "" || out.ECHOpts != nil
	}
	if dsec == "reality" {
		ro := &RealityOpts{PublicKey: pbk}
		ro.ShortID, _ = dreal["shortId"].(string)
		ro.SpiderX, _ = dreal["spiderX"].(string)
		out.RealityOpts = ro
	}
	if sni := firstRawStr([]map[string]any{dreal, dtls}, "serverName"); sni != "" {
		out.ServerName = sni
		populated = true
	}
	if fp := firstRawStr([]map[string]any{dreal, dtls}, "fingerprint"); fp != "" {
		out.ClientFingerprint = fp
		populated = true
	}
	out.MaxReceiveBufferPerStream = xhttpReceiveBuffer(dxe, dx)
	if !populated && out.MaxReceiveBufferPerStream == nil {
		return nil, nil
	}
	return &out, nil
}

func applyDownloadTLS(out *XHTTPDownloadSettings, tls map[string]any) error {
	if alpn, ok := tls["alpn"].([]any); ok {
		for _, item := range alpn {
			if s, ok := item.(string); ok && s != "" {
				out.ALPN = append(out.ALPN, s)
			}
		}
	}
	if allowInsecure, ok := tls["allowInsecure"].(bool); ok {
		out.SkipCertVerify = &allowInsecure
	}

	// Xray accepts lists. Mihomo can verify only one name and one pin.
	if raw := tls["verifyPeerCertByName"]; raw != nil {
		name, ok := raw.(string)
		if !ok || strings.ContainsRune(name, ',') {
			return errors.New("verifyPeerCertByName expects a single name")
		}
		out.NameCertVerify = strings.TrimSpace(name)
	}
	if raw := tls["pinnedPeerCertSha256"]; raw != nil {
		pin, ok := raw.(string)
		pin = strings.TrimSpace(pin)
		if !ok || (pin != "" && !isSHA256Hex(pin)) {
			return errors.New("pinnedPeerCertSha256 expects a single SHA-256 fingerprint")
		}
		out.Fingerprint = pin
	}
	if raw := tls["echConfigList"]; raw != nil && raw != "" {
		config, ok := raw.(string)
		if !ok {
			return errors.New("echConfigList expects a Base64 string")
		}
		if _, err := base64.StdEncoding.DecodeString(config); err != nil {
			return errors.New("invalid echConfigList encoding")
		}
		out.ECHOpts = &ECHOpts{Enable: true, Config: config}
	}
	return nil
}

func firstReuseSettings(candidates ...any) *XHTTPReuseSettings {
	for _, cand := range candidates {
		obj, ok := cand.(map[string]any)
		if !ok || len(obj) == 0 {
			continue
		}
		res := XHTTPReuseSettings{
			MaxConnections:   firstStr([]map[string]any{obj}, "maxConnections", "max-connections"),
			MaxConcurrency:   firstStr([]map[string]any{obj}, "maxConcurrency", "max-concurrency"),
			CMaxReuseTimes:   firstStr([]map[string]any{obj}, "cMaxReuseTimes", "c-max-reuse-times"),
			HMaxRequestTimes: firstStr([]map[string]any{obj}, "hMaxRequestTimes", "h-max-request-times"),
			HMaxReusableSecs: firstStr([]map[string]any{obj}, "hMaxReusableSecs", "h-max-reusable-secs"),
		}
		for _, k := range []string{"hKeepAlivePeriod", "h-keep-alive-period"} {
			if n, ok := asFloat64(obj[k]); ok {
				res.HKeepAlivePeriod = &n
				break
			}
		}
		if res != (XHTTPReuseSettings{}) {
			return &res
		}
	}
	return nil
}

func mapField(m map[string]any, key string) any {
	if m == nil {
		return nil
	}
	return m[key]
}

func firstStr(objs []map[string]any, keys ...string) string {
	for _, o := range objs {
		if o == nil {
			continue
		}
		for _, k := range keys {
			switch v := o[k].(type) {
			case string:
				if v != "" {
					return v
				}
			case float64:
				// Mihomo parses ranges as decimal integers, so even 1e+06 is too fancy.
				return strconv.FormatFloat(v, 'f', -1, 64)
			case bool:
				return strconv.FormatBool(v)
			}
		}
	}
	return ""
}

func firstRawStr(objs []map[string]any, keys ...string) string {
	for _, o := range objs {
		if o == nil {
			continue
		}
		for _, k := range keys {
			if s, ok := o[k].(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}

func firstNonNil(objs []map[string]any, keys ...string) (any, bool) {
	for _, o := range objs {
		if o == nil {
			continue
		}
		for _, k := range keys {
			if v, exists := o[k]; exists && v != nil {
				return v, true
			}
		}
	}
	return nil, false
}

func firstObj(objs []map[string]any, keys ...string) map[string]any {
	for _, o := range objs {
		if o == nil {
			continue
		}
		for _, k := range keys {
			if m, ok := o[k].(map[string]any); ok && len(m) > 0 {
				return m
			}
		}
	}
	return nil
}

func xhttpReceiveBuffer(objs ...map[string]any) *int64 {
	for _, o := range objs {
		// Prefer Xray's h2Params, keeping older flat links usable.
		h2, _ := o["h2Params"].(map[string]any)
		raw, ok := firstNonNil([]map[string]any{h2, o},
			"maxReceiveBufferPerStream", "MaxReceiveBufferPerStream", "max-receive-buffer-per-stream")
		if !ok {
			continue
		}
		n, ok := asFloat64(raw)
		if i := int64(n); ok && float64(i) == n && i >= 0 && i <= 2147483647 {
			return &i
		}
	}
	return nil
}

func asFloat64(raw any) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		return v, true
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return n, err == nil
	default:
		return 0, false
	}
}

func asNonEmptyString(raw any) string {
	if raw == nil {
		return ""
	}
	return fmt.Sprint(raw)
}
