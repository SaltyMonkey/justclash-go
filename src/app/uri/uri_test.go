package uri

import (
	"encoding/base64"
	"encoding/json/v2"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestParseDirectAndSocks5(t *testing.T) {
	parsedDirect, err := Parse("direct://", Options{Name: "d1", InterfaceName: "eth0", RoutingMark: 256, IPVersion: "ipv4"})
	if err != nil {
		t.Fatal(err)
	}
	direct := parsedDirect.(*DirectProxy)
	if direct.Type != "direct" || !direct.UDP || direct.InterfaceName != "eth0" || direct.RoutingMark != 256 {
		t.Fatalf("unexpected direct proxy: %+v", direct)
	}
	rawDirect := mustMarshalJSON(t, direct)
	if strings.Contains(rawDirect, `"server"`) || strings.Contains(rawDirect, `"port"`) {
		t.Fatalf("expected direct JSON to omit server/port: %s", rawDirect)
	}

	parsedS5, err := Parse("socks5+resolve://user%3A1:p%2Bas@[2001:db8::1]:1081?foo=bar#tag", Options{Name: "s1"})
	if err != nil {
		t.Fatal(err)
	}
	s5 := parsedS5.(*Socks5Proxy)
	if s5.Type != "socks5" || s5.Server != "2001:db8::1" || s5.Port != 1081 ||
		!s5.ResolveDestination || s5.Username != "user:1" || s5.Password != "p+as" {
		t.Fatalf("unexpected socks5 proxy: %+v", s5)
	}

	if _, err := Parse("socks5://2001:db8::1:1080", Options{Name: "bad"}); err == nil {
		t.Fatal("expected unbracketed IPv6 to fail")
	}
}

func TestParseSudokuSSHMieru(t *testing.T) {
	sudokuJSON := `{"h":"example.com","p":8443,"k":"secret","a":"up_prefer_ascii_down_prefer_entropy","x":true,"hm":"stream","hd":false}`
	sudokuURI := "sudoku://" + base64.RawURLEncoding.EncodeToString([]byte(sudokuJSON))
	parsedSu, err := Parse(sudokuURI, Options{Name: "su1"})
	if err != nil {
		t.Fatal(err)
	}
	su := parsedSu.(*SudokuProxy)
	if su.Type != "sudoku" || su.TableType != "up_ascii_down_entropy" ||
		su.EnablePureDownlink || su.PaddingMin != 5 || su.PaddingMax != 15 {
		t.Fatalf("unexpected sudoku proxy: %+v", su)
	}
	if su.HTTPMask == nil || su.HTTPMask.Mode != "stream" || su.HTTPMask.Disable != false {
		t.Fatalf("unexpected sudoku httpmask: %+v", su.HTTPMask)
	}
	if raw := mustMarshalJSON(t, su); !strings.Contains(raw, `"enable-pure-downlink":false`) {
		t.Fatalf("expected explicit enable-pure-downlink=false in sudoku JSON: %s", raw)
	}

	parsedSSH, err := Parse("ssh://alice:p%2Bss;fingerprint=x@host.example/ignored?host-key=ssh-ed25519%20AAA,ssh-rsa%20BBB", Options{Name: "sh1"})
	if err != nil {
		t.Fatal(err)
	}
	sshObj := parsedSSH.(*SSHProxy)
	if sshObj.Type != "ssh" || sshObj.Port != 22 || sshObj.Password != "p+ss" || sshObj.UDP {
		t.Fatalf("unexpected ssh proxy: %+v", sshObj)
	}
	if !reflect.DeepEqual(sshObj.HostKey, []string{"ssh-ed25519 AAA", "ssh-rsa BBB"}) {
		t.Fatalf("unexpected ssh host-key: %+v", sshObj.HostKey)
	}
	if raw := mustMarshalJSON(t, sshObj); strings.Contains(raw, `"udp"`) {
		t.Fatalf("expected ssh JSON to omit udp: %s", raw)
	}

	parsedMieru, err := Parse("mierus://u:p@example.com?port=2000-2010&protocol=tcp&multiplexing=MULTIPLEXING_HIGH", Options{Name: "m1"})
	if err != nil {
		t.Fatal(err)
	}
	mieruObj := parsedMieru.(*MieruProxy)
	if mieruObj.Type != "mieru" || mieruObj.Port != 0 || mieruObj.PortRange != "2000-2010" || mieruObj.Transport != "TCP" {
		t.Fatalf("unexpected mieru proxy: %+v", mieruObj)
	}
	if raw := mustMarshalJSON(t, mieruObj); strings.Contains(raw, `"port":`) {
		t.Fatalf("expected mieru port-range JSON to omit port: %s", raw)
	}
}

func TestParseSudokuV2TSudoku(t *testing.T) {
	httphtJSON := url.QueryEscape(`{"enable":true,"host":"https://cdn.example.com:8443/prefix"}`)
	var warnings []string
	opts := Options{
		Name: "su2",
		Warn: func(msg string) { warnings = append(warnings, msg) },
	}

	link := "tsudoku://SRV_PUB_KEY:USR%2BPRIV_KEY@[2001:db8::1]:443?mode=global&udp=force&padding-rate=0.1&conns=4&low-entropy=true&httpht=" + httphtJSON + "#label"
	parsed, err := Parse(link, opts)
	if err != nil {
		t.Fatal(err)
	}
	su := parsed.(*SudokuV2Proxy)
	if su.Type != "sudoku" || su.Name != "su2" || su.Server != "2001:db8::1" || su.Port != 443 || !su.UDP {
		t.Fatalf("unexpected sudoku v2 base: %+v", su)
	}
	if su.ServerKey != "SRV_PUB_KEY" || su.Key != "USR+PRIV_KEY" {
		t.Fatalf("unexpected sudoku v2 keys: server-key=%q key=%q", su.ServerKey, su.Key)
	}
	if su.UDPMode != "force" || su.Conns != 4 || su.TableType != "prefer_entropy" {
		t.Fatalf("unexpected sudoku v2 options: %+v", su)
	}
	if su.PaddingRate == nil || *su.PaddingRate != 0.1 {
		t.Fatalf("unexpected padding-rate: %v", su.PaddingRate)
	}
	if su.HTTPMask == nil || su.HTTPMask.Disable != false || su.HTTPMask.TLS != true || su.HTTPMask.Host != "cdn.example.com:8443" {
		t.Fatalf("unexpected sudoku v2 httpmask: %+v", su.HTTPMask)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "httpht path/query") {
		t.Fatalf("expected httpht path warning, got %v", warnings)
	}
	raw := mustMarshalJSON(t, su)
	for _, want := range []string{
		`"server-key":"SRV_PUB_KEY"`,
		`"key":"USR+PRIV_KEY"`,
		`"udp-mode":"force"`,
		`"padding-rate":0.1`,
		`"conns":4`,
		`"table-type":"prefer_entropy"`,
		`"httpmask":{"disable":false,"tls":true,"host":"cdn.example.com:8443"}`,
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("missing %s in sudoku v2 JSON: %s", want, raw)
		}
	}
	for _, forbidden := range []string{`"aead-method"`, `"padding-min"`, `"padding-max"`, `"enable-pure-downlink"`, `"mode"`} {
		if strings.Contains(raw, forbidden) {
			t.Errorf("unexpected v1/client field %s in sudoku v2 JSON: %s", forbidden, raw)
		}
	}

	// sudoku:// authority form is treated as v2, and JSON-quoted string values work.
	parsedAlias, err := Parse(`sudoku://SRVKEY:PRIVKEY@203.0.113.7:443?udp=%22off%22&padding-rate=0&low-entropy=false&httpht=`+url.QueryEscape(`{"enable":false,"host":"https://ignored.example"}`)+`#name`, Options{Name: "su2b"})
	if err != nil {
		t.Fatal(err)
	}
	alias := parsedAlias.(*SudokuV2Proxy)
	if alias.Server != "203.0.113.7" || alias.Port != 443 || alias.UDPMode != "off" || alias.HTTPMask != nil || alias.TableType != "" {
		t.Fatalf("unexpected sudoku:// v2 proxy: %+v", alias)
	}
	if alias.PaddingRate == nil || *alias.PaddingRate != 0 {
		t.Fatalf("expected explicit padding-rate=0, got %v", alias.PaddingRate)
	}
	if aliasRaw := mustMarshalJSON(t, alias); !strings.Contains(aliasRaw, `"padding-rate":0`) || strings.Contains(aliasRaw, `"httpmask"`) {
		t.Fatalf("unexpected sudoku:// v2 JSON: %s", aliasRaw)
	}

	// httpht enabled without host leaves host empty and TLS false.
	parsedNoHost, err := Parse(`tsudoku://SRVKEY:PRIVKEY@example.com:443?httpht=`+url.QueryEscape(`{"enable":true}`), Options{Name: "su2c"})
	if err != nil {
		t.Fatal(err)
	}
	noHost := parsedNoHost.(*SudokuV2Proxy)
	if noHost.HTTPMask == nil || noHost.HTTPMask.Disable != false || noHost.HTTPMask.TLS != false || noHost.HTTPMask.Host != "" {
		t.Fatalf("unexpected default httpht: %+v", noHost.HTTPMask)
	}

	// Empty authority host falls back to httpht.host (and 443/80 when port is omitted).
	var emptyHostWarnings []string
	emptyHostLink := "sudoku://SRV_KEY:PRIV_KEY@?conns=4&httpht=" + url.QueryEscape(`{"enable":true,"host":"https://test.test.test/4d2b5c3c965b71afb000a130"}`) + "&padding-rate=0.04#d"
	parsedEmptyHost, err := Parse(emptyHostLink, Options{
		Name: "su2d",
		Warn: func(msg string) { emptyHostWarnings = append(emptyHostWarnings, msg) },
	})
	if err != nil {
		t.Fatal(err)
	}
	emptyHost := parsedEmptyHost.(*SudokuV2Proxy)
	if emptyHost.Server != "test.test.test" || emptyHost.Port != 443 || emptyHost.Conns != 4 ||
		emptyHost.PaddingRate == nil || *emptyHost.PaddingRate != 0.04 ||
		emptyHost.HTTPMask == nil || emptyHost.HTTPMask.Disable != false || emptyHost.HTTPMask.TLS != true || emptyHost.HTTPMask.Host != "test.test.test" {
		t.Fatalf("unexpected empty-host sudoku v2 proxy: %+v", emptyHost)
	}
	if len(emptyHostWarnings) != 1 || !strings.Contains(emptyHostWarnings[0], "httpht path/query") {
		t.Fatalf("expected httpht path warning for empty-host link, got %v", emptyHostWarnings)
	}

	// HTTP fallback uses port 80 and preserves explicit port when provided.
	parsedHTTPHost, err := Parse("tsudoku://SRV_KEY:PRIV_KEY@?httpht="+url.QueryEscape(`{"enable":true,"host":"http://origin.example"}`), Options{Name: "su2e"})
	if err != nil {
		t.Fatal(err)
	}
	httpHost := parsedHTTPHost.(*SudokuV2Proxy)
	if httpHost.Server != "origin.example" || httpHost.Port != 80 || httpHost.HTTPMask == nil || httpHost.HTTPMask.TLS != false {
		t.Fatalf("unexpected HTTP empty-host sudoku v2 proxy: %+v", httpHost)
	}

	parsedExplicitPort, err := Parse("tsudoku://SRV_KEY:PRIV_KEY@?httpht="+url.QueryEscape(`{"enable":true,"host":"https://[2001:db8::1]:8443"}`), Options{Name: "su2f"})
	if err != nil {
		t.Fatal(err)
	}
	explicitPort := parsedExplicitPort.(*SudokuV2Proxy)
	if explicitPort.Server != "2001:db8::1" || explicitPort.Port != 8443 || explicitPort.HTTPMask == nil || explicitPort.HTTPMask.Host != "[2001:db8::1]:8443" {
		t.Fatalf("unexpected explicit-port empty-host sudoku v2 proxy: %+v", explicitPort)
	}
}

func TestParseHysteria2AndTrojan(t *testing.T) {
	pin := strings.Repeat("a", 64)
	parsedHy, err := Parse("hy2://pw%2B1@example.com:443,5000-5100?sni=cdn.example&obfs=salamander&obfs-password=op&up=50&down=100%20mbps&alpn=h3,h2&fingerprint="+pin+"&ech=cfg", Options{Name: "hy1"})
	if err != nil {
		t.Fatal(err)
	}
	hy := parsedHy.(*Hysteria2Proxy)
	if hy.Type != "hysteria2" || hy.Port != 443 || hy.Ports != "443,5000-5100" ||
		hy.Password != "pw+1" || hy.Up != 50 || hy.Down != "100 mbps" || hy.Fingerprint != pin {
		t.Fatalf("unexpected hysteria2 proxy: %+v", hy)
	}
	if hy.ECHOpts == nil || !hy.ECHOpts.Enable || hy.ECHOpts.Config != "cfg" {
		t.Fatalf("unexpected hysteria2 ech-opts: %+v", hy.ECHOpts)
	}

	parsedTr, err := Parse("trojan://secret@example.com?type=ws&path=%2Fws%3Fed%3D2048%26eh%3DSec-WebSocket-Protocol&host=ws.example", Options{Name: "tr1", RandomUA: "UA/1"})
	if err != nil {
		t.Fatal(err)
	}
	tr := parsedTr.(*TrojanProxy)
	if tr.Type != "trojan" || !tr.TLS || tr.Network != "ws" {
		t.Fatalf("unexpected trojan proxy: %+v", tr)
	}
	if tr.WSOpts == nil || tr.WSOpts.Path != "/ws" || tr.WSOpts.MaxEarlyData != 2048 || tr.WSOpts.EarlyDataHeaderName != "Sec-WebSocket-Protocol" {
		t.Fatalf("unexpected trojan ws-opts: %+v", tr.WSOpts)
	}

	parsedTrReality, err := Parse("trojan://secret@example.com?security=reality&pbk=KEY&sid=01&support-x25519mlkem768=0", Options{Name: "tr-reality"})
	if err != nil {
		t.Fatal(err)
	}
	trReality := parsedTrReality.(*TrojanProxy)
	if trReality.RealityOpts == nil || trReality.RealityOpts.SupportX25519MLKEM768 == nil || *trReality.RealityOpts.SupportX25519MLKEM768 || trReality.RealityOpts.PublicKey != "KEY" {
		t.Fatalf("unexpected trojan reality-opts: %+v", trReality.RealityOpts)
	}

	parsedTrPlain, err := Parse("trojan://secret@example.com?security=none", Options{Name: "tr2"})
	if err != nil {
		t.Fatal(err)
	}
	if raw := mustMarshalJSON(t, parsedTrPlain); !strings.Contains(raw, `"tls":false`) {
		t.Fatalf("expected explicit tls=false in trojan JSON: %s", raw)
	}
}

func TestParseShadowsocksVariants(t *testing.T) {
	// SIP002 with obfs + uot=2
	cred := base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:my-pass"))
	parsedSS, err := Parse("ss://"+cred+"@example.com:8388?plugin="+url.QueryEscape("obfs-local;obfs=tls;obfs-host=cdn.example")+"&uot=2", Options{Name: "ss1"})
	if err != nil {
		t.Fatal(err)
	}
	ss := parsedSS.(*ShadowsocksProxy)
	if ss.Cipher != "aes-256-gcm" || ss.Password != "my-pass" || !ss.UDPOverTCP || ss.UDPOverTCPVersion == nil || *ss.UDPOverTCPVersion != 2 {
		t.Fatalf("unexpected ss proxy: %+v", ss)
	}
	obfsOpts, ok := ss.PluginOpts.(*SSObfsOpts)
	if ss.Plugin != "obfs" || !ok || obfsOpts.Mode != "tls" || obfsOpts.Host != "cdn.example" {
		t.Fatalf("unexpected ss plugin: %#v", ss.PluginOpts)
	}

	// Legacy base64
	legacy := "ss://" + base64.RawStdEncoding.EncodeToString([]byte("chacha20-ietf-poly1305:pw@1.2.3.4:9000"))
	parsedLegacy, err := Parse(legacy, Options{Name: "ss2"})
	if err != nil {
		t.Fatal(err)
	}
	ssLegacy := parsedLegacy.(*ShadowsocksProxy)
	if ssLegacy.Server != "1.2.3.4" || ssLegacy.Port != 9000 || ssLegacy.Cipher != "chacha20-ietf-poly1305" {
		t.Fatalf("unexpected legacy ss: %+v", ssLegacy)
	}

	// SS-2022 plain userinfo keeps base64 PSK intact
	parsed2022, err := Parse("ss://2022-blake3-aes-128-gcm:AAAAAAAAAAAAAAAAAAAAAA%3D%3D@example.com:8388?plugin=v2ray%3Bmode%3Dws%3Bhost%3Dh.example%3Btls", Options{Name: "ss3", RandomUA: "UA/1"})
	if err != nil {
		t.Fatal(err)
	}
	ss2022 := parsed2022.(*ShadowsocksProxy)
	if ss2022.Password != "AAAAAAAAAAAAAAAAAAAAAA==" || ss2022.Plugin != "v2ray-plugin" {
		t.Fatalf("unexpected ss2022: %+v", ss2022)
	}
	po := ss2022.PluginOpts.(*SSV2RayPluginOpts)
	if po.Headers["User-Agent"] != "UA/1" || po.Headers["Host"] != "h.example" {
		t.Fatalf("unexpected v2ray-plugin headers: %#v", po.Headers)
	}
}

func TestParseVMessLegacyAndAEAD(t *testing.T) {
	legacyJSON := `{"add":"example.com","port":"443","id":"11111111-1111-1111-1111-111111111111","aid":"2","net":"ws","tls":"tls","host":"ws.example","path":"/v","alpn":["h2","http/1.1"]}`
	parsedVM, err := Parse("vmess://"+base64.StdEncoding.EncodeToString([]byte(legacyJSON)), Options{Name: "vm1"})
	if err != nil {
		t.Fatal(err)
	}
	vm := parsedVM.(*VMessProxy)
	if vm.Type != "vmess" || vm.AlterID != 2 || !vm.TLS || vm.ServerName != "ws.example" {
		t.Fatalf("unexpected legacy vmess: %+v", vm)
	}
	if !reflect.DeepEqual(vm.ALPN, []string{"h2", "http/1.1"}) {
		t.Fatalf("unexpected vmess alpn: %+v", vm.ALPN)
	}

	parsedAEAD, err := Parse("vmess://11111111-1111-1111-1111-111111111111@example.com:443?type=grpc&serviceName=svc&security=tls&packetEncoding=packet", Options{Name: "vm2"})
	if err != nil {
		t.Fatal(err)
	}
	aead := parsedAEAD.(*VMessProxy)
	if aead.Network != "grpc" || !aead.PacketAddr || aead.XUDP {
		t.Fatalf("unexpected aead vmess: %+v", aead)
	}
	if raw := mustMarshalJSON(t, aead); !strings.Contains(raw, `"alterId":0`) {
		t.Fatalf("expected explicit alterId=0 in vmess JSON: %s", raw)
	}
}

func TestParseVLESSXHTTPAndDownloadSettings(t *testing.T) {
	extra := `{"path":"/extra","host":"extra.example","mode":"packet-up","xPaddingBytes":"100-200","xmux":{"maxConnections":"4","hKeepAlivePeriod":30},"downloadSettings":{"address":"dl.example","port":443,"security":"reality","xhttpSettings":{"path":"/dl"},"realitySettings":{"publicKey":"PUB","shortId":"ab","serverName":"sni.example","fingerprint":"chrome"}}}`
	link := "vless://11111111-1111-1111-1111-111111111111@main.example:443?type=xhttp&security=reality&pbk=MAINPUB&sid=01&extra=" + url.QueryEscape(extra)

	parsedVL, err := Parse(link, Options{Name: "vl1"})
	if err != nil {
		t.Fatal(err)
	}
	vl := parsedVL.(*VLESSProxy)
	if vl.Type != "vless" || vl.Network != "xhttp" || !vl.TLS {
		t.Fatalf("unexpected vless proxy: %+v", vl)
	}

	xo := vl.XHTTPOpts
	if xo == nil || xo.Path != "/extra" || xo.Host != "extra.example" || xo.Mode != "packet-up" || xo.XPaddingBytes != "100-200" {
		t.Fatalf("unexpected xhttp-opts: %+v", xo)
	}
	if xo.ReuseSettings == nil || xo.ReuseSettings.MaxConnections != "4" || xo.ReuseSettings.HKeepAlivePeriod == nil || *xo.ReuseSettings.HKeepAlivePeriod != 30 {
		t.Fatalf("unexpected reuse-settings: %+v", xo.ReuseSettings)
	}
	dl := xo.DownloadSettings
	if dl == nil || dl.Server != "dl.example" || dl.Port != 443 || dl.Path != "/dl" || dl.ServerName != "sni.example" || dl.ClientFingerprint != "chrome" {
		t.Fatalf("unexpected download-settings: %+v", dl)
	}
	if dl.RealityOpts == nil || dl.RealityOpts.PublicKey != "PUB" || dl.RealityOpts.SupportX25519MLKEM768 != nil {
		t.Fatalf("unexpected download reality-opts: %+v", dl.RealityOpts)
	}
	if raw := mustMarshalJSON(t, dl.RealityOpts); strings.Contains(raw, "support-x25519mlkem768") {
		t.Fatalf("expected download reality-opts to omit support-x25519mlkem768: %s", raw)
	}
}

func TestParseVLESSXHTTPDownloadTLS(t *testing.T) {
	const tls = "security=tls&allowInsecure=true"
	const reality = "security=reality&pbk=outer"
	for _, tc := range []struct {
		name, parent, download string
		want                   map[string]any
	}{
		{"empty", tls, `{}`, nil},
		{"inherit", reality, `{"port":9443}`, map[string]any{"port": float64(9443)}},
		{"disable TLS", tls, `{"security":"none"}`, map[string]any{"tls": false}},
		{"enable TLS", "security=none", `{"security":"tls"}`, map[string]any{"tls": true}},
		{"verify", tls, `{"security":"tls","tlsSettings":{"allowInsecure":false}}`,
			map[string]any{"tls": true, "skip-cert-verify": false}},
		{"verify inherited TLS", tls, `{"tlsSettings":{"allowInsecure":false}}`,
			map[string]any{"skip-cert-verify": false}},
		{"skip verification", "security=tls", `{"security":"tls","tlsSettings":{"allowInsecure":true}}`,
			map[string]any{"tls": true, "skip-cert-verify": true}},
		{"REALITY to TLS", reality, `{"security":"tls"}`,
			map[string]any{"tls": true, "reality-opts": map[string]any{"public-key": ""}}},
		{"REALITY to none", reality, `{"security":"none"}`,
			map[string]any{"tls": false, "reality-opts": map[string]any{"public-key": ""}}},
		{"replace REALITY", reality, `{"security":"reality","realitySettings":{"publicKey":"inner"}}`,
			map[string]any{"tls": true, "reality-opts": map[string]any{"public-key": "inner"}}},
		{"prefer password", tls, `{"security":"reality","realitySettings":{"password":"new","publicKey":"old"}}`,
			map[string]any{"tls": true, "reality-opts": map[string]any{"public-key": "new"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			extra := url.QueryEscape(`{"downloadSettings":` + tc.download + `}`)
			parsed, err := Parse("vless://X@Y:443?type=xhttp&"+tc.parent+"&extra="+extra, Options{})
			if err != nil {
				t.Fatal(err)
			}
			proxy := parsed.(*VLESSProxy)
			if proxy.TLS != (tc.parent != "security=none") || proxy.SkipCertVerify != (tc.parent == tls) {
				t.Fatal("download settings changed the main TLS settings")
			}
			if tc.parent == reality && (proxy.RealityOpts == nil || proxy.RealityOpts.PublicKey != "outer") {
				t.Fatal("download settings changed the main REALITY settings")
			}
			var got map[string]any
			if err := json.Unmarshal([]byte(mustMarshalJSON(t, proxy.XHTTPOpts.DownloadSettings)), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("download settings = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestParseVLESSXHTTPDecimalRanges(t *testing.T) {
	const extra = `{
		"scMaxEachPostBytes": 1000000,
		"uplinkChunkSize": 1048576,
		"xPaddingBytes": "1000000-2000000",
		"scMinPostsIntervalMs": "30",
		"xmux": {"hMaxRequestTimes": 2000000},
		"downloadSettings": {"xhttpSettings": {"extra": {"xmux": {"cMaxReuseTimes": 1234567}}}}
	}`
	parsed, err := Parse("vless://X@Y:443?type=xhttp&extra="+url.QueryEscape(extra), Options{})
	if err != nil {
		t.Fatal(err)
	}
	proxy := parsed.(*VLESSProxy)
	got := mustMarshalJSON(t, proxy.XHTTPOpts)
	for _, field := range []string{
		`"sc-max-each-post-bytes":"1000000"`,
		`"uplink-chunk-size":"1048576"`,
		`"x-padding-bytes":"1000000-2000000"`,
		`"sc-min-posts-interval-ms":"30"`,
		`"h-max-request-times":"2000000"`,
		`"c-max-reuse-times":"1234567"`,
	} {
		if !strings.Contains(got, field) {
			t.Errorf("missing %s in XHTTP settings", field)
		}
	}
}

func TestParseWSEarlyDataPreservesPath(t *testing.T) {
	for _, tc := range []struct {
		path, ed, eh             string
		wantPath, wantED, wantEH string
	}{
		{"/a?x=&y=1", "", "", "/a?x=&y=1", "", ""},
		{"/a?ed=32&k=", "", "", "/a?k=", "32", ""},
		{"/a?x=&x&ed=512&x=a=b&eh=X%2DTest", "", "", "/a?x=&x&x=a=b", "512", "X-Test"},
		{"/a?ed=&eh=&ed=bad&flag", "", "", "/a?ed=&eh=&ed=bad&flag", "", ""},
		{"/a?ed=32&eh=X-Test", "64", "X-Outer", "/a", "64", "X-Outer"},
		{"/a?x=%26%3D+&ed=8&=v", "", "", "/a?x=%26%3D+&=v", "8", ""},
	} {
		t.Run(tc.path, func(t *testing.T) {
			ed, eh, path := parseWSEarlyData(tc.path, tc.ed, tc.eh)
			if path != tc.wantPath || ed != tc.wantED || eh != tc.wantEH {
				t.Errorf("got path=%q ed=%q eh=%q, want path=%q ed=%q eh=%q",
					path, ed, eh, tc.wantPath, tc.wantED, tc.wantEH)
			}
		})
	}
}

func TestParseUnsupportedScheme(t *testing.T) {
	if _, err := Parse("wireguard://example.com", Options{Name: "x"}); err == nil {
		t.Fatal("expected unsupported scheme error")
	}
}

func mustMarshalJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	return string(b)
}
