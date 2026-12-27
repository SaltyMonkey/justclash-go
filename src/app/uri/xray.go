package uri

import (
	"errors"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
)

type xrayQuery struct {
	network     string
	mode        string
	httpUpgrade bool
	params      []queryParam
}

// parseXrayQuery keeps protocol-specific parameters in their original order.
func parseXrayQuery(protocol, raw string) (xrayQuery, error) {
	params := parseQueryParams(raw)
	q := xrayQuery{network: "tcp", params: params[:0]}
	for _, p := range params {
		switch queryDecode(p.key) {
		case "type":
			q.network = strings.ToLower(queryDecode(p.value))
		case "mode":
			q.mode = queryDecode(p.value)
		case "pqv", "mldsa65Verify":
			if p.value != "" {
				return q, errUnsupportedPQV
			}
		case "fm", "finalmask":
			if err := validateFinalMask(queryDecode(p.value)); err != nil {
				return q, err
			}
		default:
			q.params = append(q.params, p)
		}
	}

	// A mode can precede type in a link. It means different things for gRPC and XHTTP.
	switch q.network {
	case "raw":
		q.network = "tcp"
	case "websocket", "httpupgrade":
		q.httpUpgrade = q.network == "httpupgrade"
		q.network = "ws"
	case "tcp", "ws":
	case "grpc":
		if q.mode != "" && !strings.EqualFold(q.mode, "gun") {
			return q, errors.New("unsupported gRPC mode")
		}
	case "http", "h2":
		if protocol == "trojan" {
			return q, errUnsupportedTransport
		}
	case "xhttp", "splithttp":
		if protocol != "vless" {
			return q, errUnsupportedTransport
		}
		q.network = "xhttp"
	case "mkcp", "kcp", "mekya":
		if protocol != "vmess" {
			return q, errUnsupportedTransport
		}
	default:
		return q, errUnsupportedTransport
	}
	return q, nil
}

var (
	errUnsupportedTransport = errors.New("unsupported transport")
	errUnsupportedPQV       = errors.New("REALITY ML-DSA-65 verification is unsupported")
	errUnsupportedFinalMask = errors.New("FinalMask is unsupported")
)

// An empty mask has no effect. Never silently drop a configured transport layer.
func validateFinalMask(raw any) error {
	if s, ok := raw.(string); ok {
		if s == "" {
			return nil
		}
		var err error
		raw, err = jsonutil.Decode[any]([]byte(s))
		if err != nil {
			return errors.New("invalid FinalMask JSON")
		}
	}
	if raw == nil {
		return nil
	}
	mask, ok := raw.(map[string]any)
	if !ok {
		return errUnsupportedFinalMask
	}
	for k, value := range mask {
		if value == nil {
			continue
		}
		if list, ok := value.([]any); ok && len(list) == 0 && (k == "tcp" || k == "udp") {
			continue
		}
		return errUnsupportedFinalMask
	}
	return nil
}
