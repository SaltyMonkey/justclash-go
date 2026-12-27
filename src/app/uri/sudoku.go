package uri

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
)

const (
	defaultSudokuPaddingMin = 5
	defaultSudokuPaddingMax = 15
)

// parseSudoku parses a base64-encoded JSON sudoku:// URI.
func parseSudoku(body string, opts Options) (*SudokuProxy, error) {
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
