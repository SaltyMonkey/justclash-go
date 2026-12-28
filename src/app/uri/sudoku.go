package uri

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
)

const (
	defaultSudokuPaddingMin = 5
	defaultSudokuPaddingMax = 15
)

// parseSudoku dispatches between Sudoku v1 base64-JSON URIs and v2 (tsudoku)
// authority-form URIs.
func parseSudoku(scheme, body string, opts Options) (Proxy, error) {
	if scheme == "tsudoku" {
		return parseSudokuV2(scheme, body, opts)
	}
	raw, _ := splitQuery(body)
	authority, _, _ := strings.Cut(raw, "/")
	if strings.ContainsRune(authority, '@') {
		return parseSudokuV2(scheme, body, opts)
	}
	return parseSudokuV1(body, opts)
}

// parseSudokuV1 parses a base64-encoded JSON sudoku:// URI.
func parseSudokuV1(body string, opts Options) (*SudokuProxy, error) {
	raw, _ := splitQuery(body)
	payload, err := base64Decode(raw)
	if err != nil {
		return nil, err
	}

	doc, err := jsonutil.DecodeObject(payload)
	if err != nil {
		return nil, errors.New("invalid JSON payload")
	}

	server, ok := doc["h"].(string)
	if !ok || server == "" {
		return nil, errors.New("missing host")
	}
	key, ok := doc["k"].(string)
	if !ok || key == "" {
		return nil, errors.New("missing key")
	}

	port, err := parseJSONPort(doc["p"])
	if err != nil {
		return nil, fmt.Errorf("invalid port: %w", err)
	}

	aeadMethod := "chacha20-poly1305"
	if e, ok := doc["e"].(string); ok && e != "" {
		aeadMethod = e
	}

	tableType := "prefer_entropy"
	if a, exists := doc["a"]; exists && a != nil {
		switch strings.ToLower(fmt.Sprint(a)) {
		case "ascii", "prefer_ascii":
			tableType = "prefer_ascii"
		case "entropy", "prefer_entropy", "":
			tableType = "prefer_entropy"
		case "up_ascii_down_entropy", "up_entropy_down_ascii":
			tableType = strings.ToLower(fmt.Sprint(a))
		case "up_prefer_ascii_down_prefer_entropy":
			tableType = "up_ascii_down_entropy"
		case "up_prefer_entropy_down_prefer_ascii":
			tableType = "up_entropy_down_ascii"
		default:
			tableType = strings.ToLower(fmt.Sprint(a))
		}
	}

	proxy := &SudokuProxy{
		BaseProxy:          newBaseProxy("sudoku", server, port, true, opts),
		Key:                key,
		AEADMethod:         aeadMethod,
		TableType:          tableType,
		PaddingMin:         defaultSudokuPaddingMin,
		PaddingMax:         defaultSudokuPaddingMax,
		EnablePureDownlink: true,
	}

	if ts, ok := doc["ts"].([]any); ok && len(ts) > 0 {
		proxy.CustomTables = ts
	} else if t, ok := doc["t"].(string); ok && t != "" {
		proxy.CustomTable = t
	}

	if packed, exists := doc["x"]; exists && packed != nil {
		if b, ok := packed.(bool); ok {
			proxy.EnablePureDownlink = !b
		}
	}

	var httpMask SudokuHTTPMask
	var hasHTTPMask bool
	if hd, exists := doc["hd"]; exists && hd != nil {
		httpMask.Disable = hd
		hasHTTPMask = true
	}
	if hm, ok := doc["hm"].(string); ok && hm != "" {
		httpMask.Mode = hm
		hasHTTPMask = true
	}
	if ht, exists := doc["ht"]; exists && ht != nil {
		httpMask.TLS = ht
		hasHTTPMask = true
	}
	if hh, ok := doc["hh"].(string); ok && hh != "" {
		httpMask.Host = hh
		hasHTTPMask = true
	}
	if hy, ok := doc["hy"].(string); ok && hy != "" {
		httpMask.PathRoot = hy
		hasHTTPMask = true
	}
	if hx, ok := doc["hx"].(string); ok && hx != "" {
		httpMask.Multiplex = hx
		hasHTTPMask = true
	}
	if hasHTTPMask {
		proxy.HTTPMask = &httpMask
	}

	return proxy, nil
}

// parseSudokuV2 parses a tsudoku (Sudoku v2) URI:
// sudoku://SERVER-KEY:PRIVATE-KEY@host:port?field=value...#name
// or tsudoku://SERVER-KEY:PRIVATE-KEY@host:port?field=value...#name.
func parseSudokuV2(scheme, body string, opts Options) (*SudokuV2Proxy, error) {
	raw, query := splitQuery(body)
	authority, _, _ := strings.Cut(raw, "/")

	idx := strings.LastIndexByte(authority, '@')
	if idx < 0 {
		return nil, errors.New("missing userinfo")
	}
	userinfo := authority[:idx]
	hostport := authority[idx+1:]

	rawServerKey, rawPrivateKey, hasPass := strings.Cut(userinfo, ":")
	if !hasPass {
		return nil, errors.New("missing private key")
	}
	serverKey, err := percentDecode(rawServerKey)
	if err != nil {
		return nil, err
	}
	privateKey, err := percentDecode(rawPrivateKey)
	if err != nil {
		return nil, err
	}
	if serverKey == "" {
		return nil, errors.New("missing server-key")
	}
	if privateKey == "" {
		return nil, errors.New("missing private key")
	}
	if err := checkNoControlChars(serverKey, privateKey); err != nil {
		return nil, err
	}

	var (
		udpMode     string
		paddingRate *float64
		tableType   string
		conns       int
		httpMask    *SudokuHTTPMask
	)

	for _, p := range parseQueryParams(query) {
		key, err := url.QueryUnescape(p.key)
		if err != nil {
			return nil, errors.New("invalid percent encoding")
		}
		switch key {
		case "udp":
			val, err := url.QueryUnescape(p.value)
			if err != nil {
				return nil, errors.New("invalid percent encoding")
			}
			mode, err := decodeSudokuV2StringParam(val)
			if err != nil {
				return nil, errors.New("invalid udp mode")
			}
			mode = strings.ToLower(strings.TrimSpace(mode))
			switch mode {
			case "on", "off", "force":
				udpMode = mode
			default:
				return nil, errors.New("unsupported udp mode")
			}
		case "padding-rate":
			val, err := url.QueryUnescape(p.value)
			if err != nil {
				return nil, errors.New("invalid percent encoding")
			}
			rate, err := jsonutil.Decode[float64]([]byte(val))
			if err != nil || math.IsNaN(rate) || math.IsInf(rate, 0) || rate < 0 || rate > 1 {
				return nil, errors.New("padding-rate must be a number in [0, 1]")
			}
			paddingRate = &rate
		case "conns":
			val, err := url.QueryUnescape(p.value)
			if err != nil {
				return nil, errors.New("invalid percent encoding")
			}
			n, err := jsonutil.Decode[int]([]byte(val))
			if err != nil || n < 1 {
				return nil, errors.New("invalid conns")
			}
			conns = n
		case "low-entropy":
			val, err := url.QueryUnescape(p.value)
			if err != nil {
				return nil, errors.New("invalid percent encoding")
			}
			lowEntropy, err := jsonutil.Decode[bool]([]byte(val))
			if err != nil {
				return nil, errors.New("invalid low-entropy")
			}
			if lowEntropy {
				tableType = "prefer_entropy"
			} else {
				tableType = ""
			}
		case "httpht":
			val, err := url.QueryUnescape(p.value)
			if err != nil {
				return nil, errors.New("invalid percent encoding")
			}
			httpMask, err = parseSudokuV2HTTPHT(scheme, val, opts)
			if err != nil {
				return nil, err
			}
		}
	}

	if httpMask != nil && udpMode == "force" && httpMask.TLS != true {
		return nil, errors.New("httpht with udp=force requires https:// host (HTTP/3)")
	}

	var (
		server  string
		rawPort string
		port    int
	)
	if hostport == "" {
		if httpMask == nil || httpMask.Host == "" {
			return nil, errors.New("empty host")
		}
		server, rawPort, err = parseHostPort(httpMask.Host)
		if err != nil {
			return nil, err
		}
		defaultPort := defaults.HTTPPort
		if httpMask.TLS == true {
			defaultPort = defaults.TLSPort
		}
		port, err = normalizePort(rawPort, defaultPort)
		if err != nil {
			return nil, err
		}
	} else {
		server, rawPort, err = parseHostPort(hostport)
		if err != nil {
			return nil, err
		}
		port, err = normalizePort(rawPort, 0)
		if err != nil {
			return nil, err
		}
	}

	return &SudokuV2Proxy{
		BaseProxy:   newBaseProxy("sudoku", server, port, true, opts),
		Key:         privateKey,
		ServerKey:   serverKey,
		PaddingRate: paddingRate,
		TableType:   tableType,
		UDPMode:     udpMode,
		Conns:       conns,
		HTTPMask:    httpMask,
	}, nil
}

func decodeSudokuV2StringParam(val string) (string, error) {
	if jsontext.Value(val).IsValid() {
		return jsonutil.Decode[string]([]byte(val))
	}
	return val, nil
}

func parseSudokuV2HTTPHT(scheme, raw string, opts Options) (*SudokuHTTPMask, error) {
	doc, err := jsonutil.DecodeObject([]byte(raw))
	if err != nil {
		return nil, errors.New("invalid httpht JSON")
	}
	var enabled bool
	if v, exists := doc["enable"]; exists && v != nil {
		b, ok := v.(bool)
		if !ok {
			return nil, errors.New("invalid httpht enable")
		}
		enabled = b
	}
	if !enabled {
		return nil, nil
	}

	var rawHost string
	if v, exists := doc["host"]; exists && v != nil {
		s, ok := v.(string)
		if !ok {
			return nil, errors.New("invalid httpht host")
		}
		rawHost = strings.TrimSpace(s)
	}

	hm := &SudokuHTTPMask{
		Disable: false,
		TLS:     false,
	}
	if rawHost == "" {
		return hm, nil
	}
	if strings.Contains(rawHost, "://") {
		u, err := url.Parse(rawHost)
		if err != nil || u.Host == "" {
			return nil, errors.New("invalid httpht host")
		}
		switch strings.ToLower(u.Scheme) {
		case "https":
			hm.TLS = true
		case "http":
			hm.TLS = false
		default:
			return nil, errors.New("unsupported httpht host scheme")
		}
		if err := checkNoControlChars(u.Host); err != nil {
			return nil, err
		}
		hm.Host = u.Host
		// Mihomo v1.19.36 (newSudokuV2) hardcodes Path: "/" and rejects both path-root
		// and "/" inside httpmask.host even though httpht.NewDialer accepts a URL prefix.
		// The tsudoku server itself ignores the prefix (auth token derives from server-key),
		// so dropping it only matters when an upstream reverse proxy/CDN routes by that prefix.
		if (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
			if opts.Warn != nil {
				opts.Warn(scheme + ": httpht path/query is not supported by Mihomo and was ignored")
			}
		}
		return hm, nil
	}
	if strings.ContainsRune(rawHost, '/') {
		return nil, errors.New("invalid httpht host")
	}
	if err := checkNoControlChars(rawHost); err != nil {
		return nil, err
	}
	hm.Host = rawHost
	return hm, nil
}

func parseJSONPort(raw any) (int, error) {
	switch v := raw.(type) {
	case float64:
		if v != float64(int(v)) || v < 1 || v > 65535 {
			return 0, errors.New("expected an integer in [1..65535]")
		}
		return int(v), nil
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil || n < 1 || n > 65535 {
			return 0, errors.New("expected an integer in [1..65535]")
		}
		return n, nil
	default:
		return 0, errors.New("missing or non-numeric")
	}
}
