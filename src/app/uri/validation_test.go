package uri

import (
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"testing"
)

func requireParseError(t *testing.T, link, want string) {
	t.Helper()
	proxy, err := Parse(link, Options{})
	if err == nil || proxy != nil {
		t.Fatalf("expected a nil proxy and %q", want)
	}
	if err.Error() != want {
		t.Errorf("unexpected error, wanted %q", want)
	}
}

func TestParseSafeErrors(t *testing.T) {
	encode := base64.RawStdEncoding.EncodeToString
	for _, tc := range []struct{ link, want string }{
		{"  ", "proxy URI is empty"},
		{"PRIVATE", "missing proxy URI scheme"},
		{"PRIVATE://X@Y", "unsupported proxy URI scheme"},
		{"VLess://PRIVATE", "vless: missing userinfo"},
		{"vmess://X@PRIVATE:PRIVATE", "vmess: invalid port"},
		{"trojan://X@PRIVATE:99999", "trojan: port out of range [1..65535]"},
		{"ssh://X@PRIVATE]", "ssh: invalid brackets in host"},
		{"mierus://X@[Y]PRIVATE", "mierus: unexpected suffix after IPv6 host"},
		{"hy2://PRIVATE%ZZ@Y", "hy2: invalid percent encoding"},
		{"socks5+resolve://PRIVATE%ZZ@Y", "socks5+resolve: invalid percent encoding"},
		{"ss://PRIVATE%ZZ@Y", "ss: invalid percent encoding"},
		{"vmess://" + encode([]byte(`{"add":"Y","id":"X","aid":"PRIVATE"}`)), "vmess: legacy profile: invalid alter ID"},
		{"sudoku://" + encode([]byte(`{"h":"Y","k":"X","p":"PRIVATE"}`)), "sudoku: invalid port: expected an integer in [1..65535]"},
		{"tsudoku://example.com:443", "tsudoku: missing userinfo"},
		{"tsudoku://SRV@example.com:443", "tsudoku: missing private key"},
		{"tsudoku://:PRIV@example.com:443", "tsudoku: missing server-key"},
		{"tsudoku://SRV:@example.com:443", "tsudoku: missing private key"},
		{"tsudoku://SRV%ZZ:PRIV@example.com:443", "tsudoku: invalid percent encoding"},
		{"tsudoku://SRV:PRIV%ZZ@example.com:443", "tsudoku: invalid percent encoding"},
		{"sudoku://SRV:PRIV@example.com", "sudoku: missing port"},
		{"sudoku://SRV:PRIV@?conns=4", "sudoku: empty host"},
		{"tsudoku://SRV:PRIV@?httpht=" + url.QueryEscape(`{"enable":false,"host":"https://test.test.test"}`), "tsudoku: empty host"},
		{"tsudoku://SRV:PRIV@?httpht=" + url.QueryEscape(`{"enable":true}`), "tsudoku: empty host"},
		{"tsudoku://SRV:PRIV@example.com:99999", "tsudoku: port out of range [1..65535]"},
		{"tsudoku://SRV:PRIV@example.com:443?udp=PRIVATE", "tsudoku: unsupported udp mode"},
		{"tsudoku://SRV:PRIV@example.com:443?udp=true", "tsudoku: invalid udp mode"},
		{"tsudoku://SRV:PRIV@example.com:443?padding-rate=1.5", "tsudoku: padding-rate must be a number in [0, 1]"},
		{"tsudoku://SRV:PRIV@example.com:443?padding-rate=%220.1%22", "tsudoku: padding-rate must be a number in [0, 1]"},
		{"tsudoku://SRV:PRIV@example.com:443?conns=0", "tsudoku: invalid conns"},
		{"tsudoku://SRV:PRIV@example.com:443?conns=1.5", "tsudoku: invalid conns"},
		{"tsudoku://SRV:PRIV@example.com:443?low-entropy=yes", "tsudoku: invalid low-entropy"},
		{"tsudoku://SRV:PRIV@example.com:443?httpht=%ZZ", "tsudoku: invalid percent encoding"},
		{"tsudoku://SRV:PRIV@example.com:443?httpht=[]", "tsudoku: invalid httpht JSON"},
		{"tsudoku://SRV:PRIV@example.com:443?httpht=" + url.QueryEscape(`{"enable":true,"host":"ftp://cdn.example"}`), "tsudoku: unsupported httpht host scheme"},
		{"tsudoku://SRV:PRIV@example.com:443?httpht=" + url.QueryEscape(`{"enable":true,"host":"cdn.example/path"}`), "tsudoku: invalid httpht host"},
		{"tsudoku://SRV:PRIV@example.com:443?udp=force&httpht=" + url.QueryEscape(`{"enable":true,"host":"http://cdn.example"}`), "tsudoku: httpht with udp=force requires https:// host (HTTP/3)"},
		{"tsudoku://SRV:PRIV@example.com:443?udp=force&httpht=" + url.QueryEscape(`{"enable":true}`), "tsudoku: httpht with udp=force requires https:// host (HTTP/3)"},
		{"tsudoku://SRV:PRIV@example.com:443?httpht=" + url.QueryEscape(`{"enable":"yes"}`), "tsudoku: invalid httpht enable"},
	} {
		requireParseError(t, tc.link, tc.want)
	}
}

func TestParseSecurity(t *testing.T) {
	for _, scheme := range []string{"vless", "vmess", "trojan"} {
		t.Run(scheme, func(t *testing.T) {
			base := scheme + "://X@Y:443?"
			for _, tc := range []struct{ query, reason string }{
				{"security=PRIVATE", "unsupported security mode"},
				{"security=reality", "reality requires a public key"},
				{"security=reality&pbk=", "reality requires a public key"},
				{"security=reality&pbk=%20", "reality requires a public key"},
				{"security=reality&public-key=%ZZ", "invalid public key encoding"},
			} {
				requireParseError(t, base+tc.query, scheme+": "+tc.reason)
			}
			for _, query := range []string{"", "security=none", "security=TLS", "pbk=X&security=reality", "security=reality&public-key=X"} {
				if _, err := Parse(base+query, Options{}); err != nil {
					t.Errorf("unexpected rejection of %q", query)
				}
			}
		})
	}
	requireParseError(t, "vless://X@Y?encryption=%ZZ", "vless: invalid encryption encoding")
	requireParseError(t, "vmess://X@Y?encryption=%ZZ", "vmess: invalid encryption encoding")
	requireParseError(t, "vmess://X@Y?cipher=%ZZ", "vmess: invalid encryption encoding")
}

func TestParseLegacyVMessReality(t *testing.T) {
	profile := `{"add":"Y","id":"X","tls":"reality","pbk":"A","sid":"01"}`
	parsed, err := Parse("vmess://"+base64.RawStdEncoding.EncodeToString([]byte(profile)), Options{})
	if err != nil {
		t.Fatal(err)
	}
	p := parsed.(*VMessProxy)
	if !p.TLS || p.RealityOpts == nil || p.RealityOpts.PublicKey != "A" || p.RealityOpts.ShortID != "01" {
		t.Fatal("legacy profile lost its REALITY settings")
	}
}

func TestParseLegacyVMessTLSVerifyFields(t *testing.T) {
	encode := base64.RawStdEncoding.EncodeToString
	for _, tc := range []struct {
		name     string
		fields   string
		wantSkip bool
		wantPin  string
		wantVCN  string
	}{
		{"skip-cert-verify true", `"skip-cert-verify":true`, true, "", ""},
		{"skip-cert-verify false", `"skip-cert-verify":false`, false, "", ""},
		{"skipCertVerify true", `"skipCertVerify":true`, true, "", ""},
		{"insecure string 1", `"insecure":"1"`, true, "", ""},
		{"insecure number 1", `"insecure":1`, true, "", ""},
		{"insecure bool true", `"insecure":true`, true, "", ""},
		{"insecure string 0", `"insecure":"0"`, false, "", ""},
		{"allowInsecure false with skip-cert-verify true", `"allowInsecure":false,"skip-cert-verify":true`, true, "", ""},
		{"pcs and vcn", `"pcs":"AA:BB","vcn":"verify.example"`, false, "AA:BB", "verify.example"},
		{"pinSHA256 and verifyPeerCertByName", `"pinSHA256":"CC:DD","verifyPeerCertByName":"alt.example"`, false, "CC:DD", "alt.example"},
		{"name-cert-verify", `"name-cert-verify":"dash.example"`, false, "", "dash.example"},
		{"nameCertVerify", `"nameCertVerify":"camel.example"`, false, "", "camel.example"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := `{"add":"Y","id":"X","port":"443","tls":"tls",` + tc.fields + `}`
			parsed, err := Parse("vmess://"+encode([]byte(profile)), Options{})
			if err != nil {
				t.Fatal(err)
			}
			p := parsed.(*VMessProxy)
			if !p.TLS || p.SkipCertVerify != tc.wantSkip || p.Fingerprint != tc.wantPin || p.NameCertVerify != tc.wantVCN {
				t.Fatalf("got skip=%v pin=%q vcn=%q, want skip=%v pin=%q vcn=%q",
					p.SkipCertVerify, p.Fingerprint, p.NameCertVerify, tc.wantSkip, tc.wantPin, tc.wantVCN)
			}
		})
	}
}

func TestParseEncodedSecurity(t *testing.T) {
	parsed, err := Parse("VMESS://X@Y?security=%74ls&encryption=a%75to&extension=optional", Options{})
	if err != nil {
		t.Fatal(err)
	}
	p := parsed.(*VMessProxy)
	if !p.TLS || p.Cipher != "auto" {
		t.Fatal("encoded settings were not decoded")
	}
}

func TestParseXHTTPErrors(t *testing.T) {
	const base = "vless://X@Y?type=xhttp&"
	requireParseError(t, base+"mode=PRIVATE", "vless: xhttp: unsupported mode")
	requireParseError(t, base+"extra=%ZZ", "vless: xhttp: invalid extra JSON")
	for _, tc := range []struct{ extra, reason string }{
		{`{"broken"`, "invalid extra JSON"},
		{`[]`, "invalid extra JSON"},
		{`{} {}`, "invalid extra JSON"},
		{`{"mode":"PRIVATE"}`, "unsupported mode"},
		{`{"mode":123}`, "unsupported mode"},
		{`{"downloadSettings":[]}`, "downloadSettings: expected an object"},
		{`{"mode":"stream-one","downloadSettings":{"port":9443}}`, "stream-one cannot be combined with downloadSettings"},
		{`{"downloadSettings":{"security":"PRIVATE"}}`, "downloadSettings: unsupported security mode"},
		{`{"downloadSettings":{"security":true}}`, "downloadSettings: unsupported security mode"},
		{`{"downloadSettings":{"security":"reality"}}`, "downloadSettings: reality requires a public key"},
		{`{"downloadSettings":{"security":"reality","realitySettings":{"password":""}}}`, "downloadSettings: reality requires a public key"},
	} {
		requireParseError(t, base+"extra="+url.QueryEscape(tc.extra), "vless: xhttp: "+tc.reason)
	}
	requireParseError(t, base+"mode=stream-one&extra="+url.QueryEscape(`{"downloadSettings":{}}`),
		"vless: xhttp: stream-one cannot be combined with downloadSettings")
}

func TestParseXHTTPContext(t *testing.T) {
	extra := url.QueryEscape(`{"downloadSettings":{"security":"PRIVATE"}}`)
	_, err := Parse("vless://X@Y?type=xhttp&extra="+extra, Options{})
	for _, prefix := range []string{"vless: ", "xhttp: ", "downloadSettings: "} {
		if err == nil || !strings.HasPrefix(err.Error(), prefix) {
			t.Fatalf("missing error context %q", prefix)
		}
		err = errors.Unwrap(err)
	}
	if err == nil || err.Error() != "unsupported security mode" {
		t.Fatal("missing validation error")
	}
}

func TestParseXHTTPModes(t *testing.T) {
	for _, mode := range []string{"auto", "stream-one", "stream-up", "packet-up"} {
		extra := url.QueryEscape(`{"headers": {"X-Test": "A+B"}}`)
		parsed, err := Parse("VLESS://X@Y?security=%74ls&type=xhttp&mode="+mode+"&extra="+extra+"#label", Options{})
		if err != nil {
			t.Fatal(err)
		}
		p := parsed.(*VLESSProxy)
		if !p.TLS || p.XHTTPOpts == nil || p.XHTTPOpts.Mode != mode || p.XHTTPOpts.Headers["X-Test"] != "A+B" {
			t.Errorf("incorrect XHTTP settings for %s", mode)
		}
	}
}

func TestParseWebSocketExtra(t *testing.T) {
	for _, tc := range []struct{ extra, header string }{
		{`{"headers":{"X-Test":"A+B"}}`, "A+B"},
		{"%ZZ", ""},
	} {
		parsed, err := Parse("vless://X@Y?type=ws&extra="+tc.extra, Options{})
		if err != nil {
			t.Fatal(err)
		}
		ws := parsed.(*VLESSProxy).WSOpts
		if header, _ := ws.Headers["X-Test"].(string); header != tc.header {
			t.Error("unexpected WebSocket header")
		}
	}
}

func TestParseShadowsocksUnsupportedCiphers(t *testing.T) {
	encode := base64.RawURLEncoding.EncodeToString
	for _, cipher := range []string{
		"chacha20-poly1305",
		"CHACHA20-POLY1305",
		"xchacha20-poly1305",
		"plain",
		"dummy",
		"rc4",
		"salsa20",
		"bf-cfb",
		"cast5-cfb",
		"des-cfb",
		"seed-cfb",
		"table",
	} {
		t.Run(cipher, func(t *testing.T) {
			requireParseError(t, "ss://"+cipher+":secret@example.com:8388", "ss: unsupported cipher")
			requireParseError(t, "ss://"+encode([]byte(cipher+":secret"))+"@example.com:8388", "ss: unsupported cipher")
		})
	}
	for _, tc := range []struct{ cipher, pass string }{
		{"chacha20-ietf-poly1305", "secret"},
		{"xchacha20-ietf-poly1305", "secret"},
		{"2022-blake3-chacha20-poly1305", "Cg2Dw4OhdBZhqbeO9ZTA3g/Gk/AvsrYZGhAJeGnQIx4="},
		{"none", "secret"},
	} {
		if _, err := Parse("ss://"+tc.cipher+":"+tc.pass+"@example.com:8388", Options{}); err != nil {
			t.Errorf("unexpected rejection of %s: %v", tc.cipher, err)
		}
	}
}

func TestParseVLESSFlow(t *testing.T) {
	for _, tc := range []struct {
		query string
		want  string
	}{
		{"type=tcp", ""},
		{"type=tcp&flow=none", ""},
		{"type=tcp&flow=xtls-rprx-vision", "xtls-rprx-vision"},
		{"type=tcp&flow=XTLS-RPRX-VISION", "xtls-rprx-vision"},
		{"type=tcp&flow=xtls-rprx-vision-udp443", "xtls-rprx-vision-udp443"},
		{"type=ws&flow=xtls-rprx-direct", ""},
	} {
		parsed, err := Parse("vless://X@example.com:443?security=tls&"+tc.query, Options{})
		if err != nil {
			t.Fatalf("unexpected error for %q: %v", tc.query, err)
		}
		if got := parsed.(*VLESSProxy).Flow; got != tc.want {
			t.Errorf("%q: flow=%q, want %q", tc.query, got, tc.want)
		}
	}
	for _, flow := range []string{"xtls-rprx-direct", "xtls-rprx-splice", "xtls-rprx-origin", "short-bad"} {
		requireParseError(t, "vless://X@example.com:443?security=tls&type=tcp&flow="+flow, "vless: unsupported flow")
	}
}

func TestParseConcatenatedVMessURI(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString([]byte(`{"add":"1.1.1.1","port":"443","id":"X","net":"tcp"}`))
	requireParseError(t, "vmess://"+b64+"socks://user:pass@2.2.2.2:1080#tag", "vmess: missing or invalid UUID")
	requireParseError(t, "vmess://"+b64+"socks%3A%2F%2Fuser:pass@2.2.2.2:1080#tag", "vmess: missing or invalid UUID")
	if _, err := Parse("vmess://"+b64+"vmess://"+b64, Options{}); err == nil {
		t.Fatal("expected concatenated legacy vmess URIs to fail")
	}
}

func TestParseSecurityModeConflicts(t *testing.T) {
	modes := []struct {
		name  string
		query string
	}{
		{"ShadowTLS", "shadow-tls-password=p"},
		{"Restls", "restls-password=p"},
		{"JLS", "jls-password=p"},
		{"REALITY", "security=reality&pbk=K"},
	}
	for _, scheme := range []string{"vless", "vmess", "trojan"} {
		t.Run(scheme, func(t *testing.T) {
			for i := 0; i < len(modes); i++ {
				for j := i + 1; j < len(modes); j++ {
					link := scheme + "://X@Y:443?" + modes[i].query + "&" + modes[j].query
					want := scheme + ": security modes are mutually exclusive: " + modes[i].name + ", " + modes[j].name
					requireParseError(t, link, want)
				}
			}

			parsed, err := Parse(scheme+"://X@Y:443?shadow-tls-password=p", Options{})
			if err != nil {
				t.Fatalf("single wrapper without security=tls: unexpected error: %v", err)
			}
			var tlsEnabled bool
			switch p := parsed.(type) {
			case *VLESSProxy:
				tlsEnabled = p.TLS
			case *VMessProxy:
				tlsEnabled = p.TLS
			case *TrojanProxy:
				tlsEnabled = p.TLS
			}
			if !tlsEnabled {
				t.Errorf("single wrapper without security=tls: expected TLS=true")
			}

			if _, err := Parse(scheme+"://X@Y:443?security=reality&pbk=K&shadow-tls-version=3", Options{}); err != nil {
				t.Errorf("shadow-tls-version without password alongside reality: unexpected error: %v", err)
			}
		})
	}

	t.Run("vmess-kcp", func(t *testing.T) {
		for _, netType := range []string{"mkcp", "kcp"} {
			for _, m := range modes[:3] {
				link := "vmess://X@Y:443?type=" + netType + "&" + m.query
				want := "vmess: " + m.name + " only supports TCP transports"
				requireParseError(t, link, want)
			}
		}
		if _, err := Parse("vmess://X@Y:443?type=kcp&security=reality&pbk=K", Options{}); err != nil {
			t.Errorf("vmess kcp with reality: unexpected error: %v", err)
		}
	})

	t.Run("reality-ws", func(t *testing.T) {
		for _, scheme := range []string{"vless", "vmess", "trojan"} {
			for _, netType := range []string{"ws", "websocket", "httpupgrade"} {
				link := scheme + "://X@Y:443?type=" + netType + "&security=reality&pbk=K"
				requireParseError(t, link, scheme+": REALITY is not supported with ws/httpupgrade transport")
			}
		}
	})
}

func TestParseLengthControlCharsDirectAndBadPercent(t *testing.T) {
	// Length limit
	tooLong := "vless://X@example.com:443?sni=" + strings.Repeat("a", maxURILength)
	requireParseError(t, tooLong, "proxy URI is too long")

	// Raw control characters
	requireParseError(t, "vless://X@example.com:443?sni=a\nb", "proxy URI contains control characters")
	requireParseError(t, "vless://X@example.com:443?sni=a\x00b", "proxy URI contains control characters")

	// Strict direct://
	if _, err := Parse("direct://", Options{}); err != nil {
		t.Fatalf("unexpected error for direct://: %v", err)
	}
	if _, err := Parse("DIRECT://", Options{}); err != nil {
		t.Fatalf("unexpected error for DIRECT://: %v", err)
	}
	for _, bad := range []string{"direct://foo", "direct://#tag", "direct://?a=1"} {
		requireParseError(t, bad, "direct: link must be exactly direct://")
	}

	// Decoded control characters in header/host fields
	requireParseError(t, "vless://X@a%0Ab.example:443", "vless: invalid host")
	requireParseError(t, "vless://X@example.com:443?sni=a%0Db", "vless: control characters are not allowed")
	requireParseError(t, "vmess://X@example.com:443?type=ws&path=%2Fws%0D%0AX-Evil:1", "vmess: control characters are not allowed")
	requireParseError(t, "trojan://X@example.com:443?type=ws&eh=X-Test%0A", "trojan: control characters are not allowed")
	requireParseError(t, "hy2://pw@example.com:443?sni=a%00b", "hy2: control characters are not allowed")
	requireParseError(t, "vless://X@example.com:443?type=ws&extra="+url.QueryEscape(`{"headers":{"X-A":"v\r\n"}}`), "vless: control characters are not allowed in headers")
	requireParseError(t, "vless://X@example.com:443?type=xhttp&extra="+url.QueryEscape(`{"headers":{"X-\nA":"v"}}`), "vless: xhttp: control characters are not allowed in headers")

	// PEM newlines (%0A) in certificate / privateKey / ssh private-key stay allowed.
	if _, err := Parse("vless://X@example.com:443?security=tls&certificate=line1%0Aline2&privateKey=k1%0Ak2", Options{}); err != nil {
		t.Errorf("PEM newlines rejected in vless: %v", err)
	}
	if _, err := Parse("ssh://user@example.com:22?private-key=k1%0Ak2", Options{}); err != nil {
		t.Errorf("PEM newlines rejected in ssh: %v", err)
	}

	// Invalid percent encoding in wrapper/sensitive fields must error, not silently drop.
	for _, tc := range []struct{ link, want string }{
		{"vless://X@Y:443?security=reality&pbk=K&shadow-tls-password=bad%ZZ", "vless: invalid percent encoding"},
		{"vless://X@Y:443?certificate=%ZZ", "vless: invalid percent encoding"},
		{"vless://X@Y:443?privateKey=%ZZ", "vless: invalid percent encoding"},
		{"vless://X@Y:443?restls-password=%ZZ", "vless: invalid percent encoding"},
		{"vless://X@Y:443?restls-script=%ZZ", "vless: invalid percent encoding"},
		{"vless://X@Y:443?jls-username=%ZZ", "vless: invalid percent encoding"},
		{"vless://X@Y:443?jls-password=%ZZ", "vless: invalid percent encoding"},
		{"vless://X@Y:443?sid=%ZZ", "vless: invalid percent encoding"},
		{"vless://X@Y:443?ech=%ZZ", "vless: invalid percent encoding"},
		{"vmess://X@Y:443?security=reality&pbk=K&shadow-tls-password=bad%ZZ", "vmess: invalid percent encoding"},
		{"trojan://X@Y:443?security=reality&pbk=K&shadow-tls-password=bad%ZZ", "trojan: invalid percent encoding"},
		{"trojan://X@Y:443?ech=%ZZ", "trojan: invalid percent encoding"},
		{"hy2://pw@Y:443?obfs=salamander&obfs-password=%ZZ", "hy2: invalid percent encoding"},
		{"hy2://pw@Y:443?ech=%ZZ", "hy2: invalid percent encoding"},
		{"ssh://user@Y:22?password=%ZZ", "ssh: invalid percent encoding"},
		{"ssh://user@Y:22?private-key=%ZZ", "ssh: invalid percent encoding"},
		{"ssh://user@Y:22?private-key-passphrase=%ZZ", "ssh: invalid percent encoding"},
	} {
		requireParseError(t, tc.link, tc.want)
	}
}
