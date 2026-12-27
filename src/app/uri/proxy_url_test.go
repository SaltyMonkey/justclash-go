package uri

import (
	"encoding/base64"
	"encoding/json/v2"
	"net/url"
	"strings"
	"testing"
)

func TestProxyURLSchemes(t *testing.T) {
	for _, tc := range []struct {
		scheme, kind string
		port         int
	}{
		{"socks", "socks5", 1080},
		{"socks5", "socks5", 1080},
		{"socks5h", "socks5", 1080},
		{"socks5+resolve", "socks5", 1080},
		{"http", "http", 80},
		{"https", "http", 443},
	} {
		t.Run(tc.scheme, func(t *testing.T) {
			p, err := Parse(strings.ToUpper(tc.scheme)+"://X/#label", Options{Name: "test", RoutingMark: 42})
			if err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			var obj map[string]any
			if err := json.Unmarshal(data, &obj); err != nil {
				t.Fatal(err)
			}
			if obj["type"] != tc.kind || obj["server"] != "X" || obj["port"] != float64(tc.port) ||
				obj["name"] != "test" || obj["routing-mark"] != float64(42) {
				t.Error("unexpected proxy metadata")
			}
			if (obj["tls"] == true) != (tc.scheme == "https") || obj["skip-cert-verify"] != nil ||
				(obj["udp"] == true) != (tc.kind == "socks5") ||
				(obj["resolve-destination"] == true) != (tc.scheme == "socks5+resolve") {
				t.Error("unexpected transport options")
			}
		})
	}
}

func TestProxyURLUserinfo(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte("X:Y:Z"))
	for _, tc := range []struct{ raw, user, pass string }{
		{"X%3AY:Z%40%2B", "X:Y", "Z@+"},
		{"X:Y:Z", "X", "Y:Z"},
		{encoded, "X", "Y:Z"},
		{url.QueryEscape(encoded), "X", "Y:Z"},
		{base64.StdEncoding.EncodeToString([]byte("X:?Z")), "X", "?Z"},
		{base64.RawURLEncoding.EncodeToString([]byte("X:~Z")), "X", "~Z"},
		{encoded + ":Z", encoded, "Z"},
		{"YWJj", "YWJj", ""},
		{"X%3AY", "X:Y", ""},
	} {
		for _, scheme := range []string{"socks", "socks5", "socks5h", "socks5+resolve", "http", "https"} {
			p, err := Parse(scheme+"://"+tc.raw+"@X:1234/", Options{})
			if err != nil {
				t.Fatal(err)
			}
			switch p := p.(type) {
			case *Socks5Proxy:
				if p.Username != tc.user || p.Password != tc.pass || p.Port != 1234 {
					t.Errorf("%s userinfo or port mismatch", scheme)
				}
			case *HTTPProxy:
				if p.Username != tc.user || p.Password != tc.pass || p.Port != 1234 {
					t.Errorf("%s userinfo or port mismatch", scheme)
				}
			default:
				t.Fatalf("unexpected type %T", p)
			}
		}
	}
	requireParseError(t, "socks5h://%ZZ@X", "socks5h: invalid percent encoding")
	requireParseError(t, "https://X:%ZZ@X", "https: invalid percent encoding")
	requireParseError(t, "http://X:bad", "http: invalid port")
	requireParseError(t, "http://X/list", "http: HTTP proxy URL must not contain a path")
	requireParseError(t, "https://X/list@Y", "https: unescaped slash in userinfo")
}

func TestVLESSBase64Authority(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte("X:123"))
	for _, tc := range []struct {
		raw, host string
		port      int
	}{
		{encoded, "X", 123},
		{url.QueryEscape(encoded), "X", 123},
		{strings.TrimRight(encoded, "="), "X", 123},
		{"YWJj", "YWJj", 443},
		{encoded + ":456", encoded, 456},
	} {
		p, err := Parse("vless://Z@"+tc.raw+"/?type=ws", Options{})
		if err != nil {
			t.Fatal(err)
		}
		v := p.(*VLESSProxy)
		if v.Server != tc.host || v.Port != tc.port || v.Network != "ws" {
			t.Error("unexpected VLESS authority or transport")
		}
	}
	bad := base64.RawStdEncoding.EncodeToString([]byte("X:abc"))
	requireParseError(t, "vless://Z@"+bad, "vless: invalid port")
}

func TestMieruSingleOutbound(t *testing.T) {
	const prefix = "mierus://X:Y@Z?"
	var warnings []string
	opts := Options{Warn: func(msg string) { warnings = append(warnings, msg) }}
	p, err := Parse(prefix+"port=1-65535&protocol=udp", opts)
	if err != nil {
		t.Fatal(err)
	}
	m := p.(*MieruProxy)
	if m.PortRange != "1-65535" || m.Port != 0 || m.Transport != "UDP" || len(warnings) != 0 {
		t.Error("expected a single outbound with the full port range")
	}
	for _, query := range []string{
		"port=10-20&protocol=tcp&port=30&protocol=udp",
		"protocol=tcp&protocol=udp&port=10-20&port=30",
		"port=10-20&port=30&port=40&protocol=tcp&protocol=udp&protocol=udp",
	} {
		warnings = nil
		p, err = Parse(prefix+query+"&multiplexing=MULTIPLEXING_LOW", opts)
		if err != nil {
			t.Fatal(err)
		}
		m = p.(*MieruProxy)
		if m.PortRange != "10-20" || m.Port != 0 || m.Transport != "TCP" || m.Multiplexing != "MULTIPLEXING_LOW" {
			t.Error("expected first pair and shared options")
		}
		if len(warnings) != 1 || warnings[0] != "mierus: multiple port/protocol pairs, using only the first pair" {
			t.Error("expected one warning without URI data")
		}
	}
	p, err = Parse(prefix+"port=10&protocol=udp&port=20-30&protocol=tcp", Options{})
	if err != nil || p.(*MieruProxy).Port != 10 || p.(*MieruProxy).PortRange != "" {
		t.Error("expected first port when no warning callback is set")
	}
	requireParseError(t, prefix+"port=10&protocol=tcp&port=20",
		"mierus: port and protocol counts must match")
	requireParseError(t, prefix+"port=10-20&protocol=tcp&protocol=udp",
		"mierus: port and protocol counts must match")
	requireParseError(t, prefix+"port=10&protocol=bad", "mierus: protocol must be TCP or UDP")
	warnings = nil
	if _, err := Parse(prefix+"port=0&port=10&protocol=tcp&protocol=udp", opts); err == nil || len(warnings) != 0 {
		t.Error("invalid first pair must fail without a success warning")
	}
	for _, invalid := range []string{"0-1", "2-1", "2-65536", "1-2-3", "-"} {
		requireParseError(t, prefix+"port="+invalid+"&protocol=tcp", "mierus: invalid port range")
	}
}
