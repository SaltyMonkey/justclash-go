package uri

import (
	"encoding/base64"
	"net/url"
	"testing"
)

func TestXrayTransportByProtocol(t *testing.T) {
	for _, protocol := range []string{"vless", "vmess", "trojan"} {
		t.Run(protocol, func(t *testing.T) {
			link := protocol + "://X@Y:443?"
			for _, network := range []string{"tcp", "raw", "ws", "websocket", "httpupgrade", "grpc", "h2", "http", "xhttp", "splithttp", "kcp", "mkcp", "mekya", "unknown"} {
				allowed := true
				switch network {
				case "http", "h2":
					allowed = protocol != "trojan"
				case "xhttp", "splithttp":
					allowed = protocol == "vless"
				case "kcp", "mkcp", "mekya":
					allowed = protocol == "vmess"
				case "unknown":
					allowed = false
				}
				if !allowed {
					requireParseError(t, link+"type="+network, protocol+": unsupported transport")
				} else if parsed, err := Parse(link+"type="+network, Options{}); err != nil {
					t.Errorf("rejected transport %s: %v", network, err)
				} else if network == "splithttp" {
					vl := parsed.(*VLESSProxy)
					if vl.Network != "xhttp" || vl.XHTTPOpts == nil {
						t.Errorf("splithttp did not normalize to xhttp: %+v", vl)
					}
				}
			}
			for _, query := range []string{"type=grpc&mode=multi", "mode=guna&type=grpc", "type=grpc&mode=other"} {
				requireParseError(t, link+query, protocol+": unsupported gRPC mode")
			}
			for _, query := range []string{"mode=gun&type=grpc", "type=ws&mode=multi", "type=raw&unknown=1"} {
				if _, err := Parse(link+query, Options{}); err != nil {
					t.Errorf("unexpected rejection: %v", err)
				}
			}
		})
	}
}

func TestXrayUnsupportedFeatures(t *testing.T) {
	for _, protocol := range []string{"vless", "vmess", "trojan"} {
		link := protocol + "://X@Y:443?"
		for _, query := range []string{"pqv=Z", "pqv=Z&pqv=", "security=reality&pbk=X&mldsa65Verify=Z"} {
			requireParseError(t, link+query, protocol+": REALITY ML-DSA-65 verification is unsupported")
		}
		for _, mask := range []string{`{"tcp":[{"type":"X"}]}`, `{"udp":[{}]}`, `{"quicParams":{"x":1}}`} {
			requireParseError(t, link+"fm="+url.QueryEscape(mask), protocol+": FinalMask is unsupported")
		}
		requireParseError(t, link+"fm=%ZZ", protocol+": invalid FinalMask JSON")
		for _, mask := range []string{"", "null", "{}", `{"tcp":[],"udp":[]}`} {
			if _, err := Parse(link+"pqv=&fm="+url.QueryEscape(mask), Options{}); err != nil {
				t.Errorf("empty options rejected: %v", err)
			}
		}
	}
}

func TestXrayDownloadFeatures(t *testing.T) {
	for _, tc := range []struct{ ds, want string }{
		{`{"security":"reality","realitySettings":{"password":"X","mldsa65Verify":"Z"}}`, "REALITY ML-DSA-65 verification is unsupported"},
		{`{"finalmask":{"udp":[{}]}}`, "FinalMask is unsupported"},
		{`{"network":"grpc"}`, "unsupported transport"},
	} {
		link := xhttpLink(`{"downloadSettings":` + tc.ds + `}`)
		requireParseError(t, link, "vless: xhttp: downloadSettings: "+tc.want)
	}
}

func TestLegacyVMessUnsupportedFeatures(t *testing.T) {
	for _, tc := range []struct{ fields, want string }{
		{`"net":"grpc","type":"multi"`, "unsupported gRPC mode"},
		{`"net":"grpc","mode":"guna"`, "unsupported gRPC mode"},
		{`"net":"grpc","multiMode":true`, "unsupported gRPC mode"},
		{`"net":"xhttp"`, "unsupported transport"},
		{`"pqv":"Z"`, "REALITY ML-DSA-65 verification is unsupported"},
		{`"fm":{"tcp":[{}]}`, "FinalMask is unsupported"},
	} {
		raw := `{"id":"X","add":"Y","port":443,` + tc.fields + `}`
		requireParseError(t, "vmess://"+base64.StdEncoding.EncodeToString([]byte(raw)), "vmess: "+tc.want)
	}
}
