package uri

import (
	"encoding/json/v2"
	"net/url"
	"strings"
	"testing"
)

func xhttpLink(extra string) string {
	return "vless://X@Y:443?security=tls&type=xhttp&extra=" + url.QueryEscape(extra)
}

func TestXHTTPReceiveBuffer(t *testing.T) {
	for _, tc := range []struct {
		fields string
		want   int64
	}{
		{`"h2Params":{"maxReceiveBufferPerStream":0}`, 0},
		{`"h2Params":{"MaxReceiveBufferPerStream":2147483647}`, 2147483647},
		{`"maxReceiveBufferPerStream":1234`, 1234},
		{`"max-receive-buffer-per-stream":"4321"`, 4321},
		{`"h2Params":{"maxReceiveBufferPerStream":42},"maxReceiveBufferPerStream":99`, 42},
	} {
		extra := `{` + tc.fields + `,"downloadSettings":{"xhttpSettings":{"extra":{` + tc.fields + `}}}}`
		proxy, err := Parse(xhttpLink(extra), Options{})
		if err != nil {
			t.Fatal(err)
		}
		opts := proxy.(*VLESSProxy).XHTTPOpts
		if opts.MaxReceiveBufferPerStream == nil || *opts.MaxReceiveBufferPerStream != tc.want {
			t.Error("uplink receive buffer mismatch")
		}
		ds := opts.DownloadSettings
		if ds == nil || ds.MaxReceiveBufferPerStream == nil || *ds.MaxReceiveBufferPerStream != tc.want {
			t.Error("download receive buffer mismatch")
		}
	}
	for _, invalid := range []string{"-1", "1.5", "2147483648"} {
		p, err := Parse(xhttpLink(`{"h2Params":{"maxReceiveBufferPerStream":`+invalid+`}}`), Options{})
		if err != nil || p.(*VLESSProxy).XHTTPOpts.MaxReceiveBufferPerStream != nil {
			t.Error("accepted invalid buffer size")
		}
	}
}

func TestXHTTPDownloadTLSFields(t *testing.T) {
	pin := strings.Repeat("AB:", 31) + "AB"
	extra := `{
		"h2Params":{"maxReceiveBufferPerStream":1024},
		"downloadSettings":{
			"security":"tls",
			"xhttpSettings":{"h2Params":{"maxReceiveBufferPerStream":0}},
			"tlsSettings":{
				"verifyPeerCertByName":"X",
				"pinnedPeerCertSha256":"` + pin + `",
				"fingerprint":"chrome",
				"echConfigList":"AQI=",
				"allowInsecure":false
			}
		}
	}`
	p, err := Parse(xhttpLink(extra), Options{})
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
	opts := obj["xhttp-opts"].(map[string]any)
	ds := opts["download-settings"].(map[string]any)
	if opts["max-receive-buffer-per-stream"] != float64(1024) || ds["max-receive-buffer-per-stream"] != float64(0) {
		t.Error("download buffer must override uplink even when zero")
	}
	if ds["name-cert-verify"] != "X" || ds["fingerprint"] != pin || ds["client-fingerprint"] != "chrome" ||
		ds["skip-cert-verify"] != false || obj["fingerprint"] != nil || obj["ech-opts"] != nil {
		t.Error("download certificate settings were lost or applied to the uplink")
	}
	ech, _ := ds["ech-opts"].(map[string]any)
	if ech["enable"] != true || ech["config"] != "AQI=" {
		t.Error("download ECH settings missing")
	}
}

func TestXHTTPDownloadTLSInheritance(t *testing.T) {
	for _, field := range []string{
		`"verifyPeerCertByName":"X"`,
		`"pinnedPeerCertSha256":"` + strings.Repeat("ab", 32) + `"`,
		`"echConfigList":"AQI="`,
	} {
		p, err := Parse(xhttpLink(`{"downloadSettings":{"tlsSettings":{`+field+`}}}`), Options{})
		if err != nil {
			t.Fatal(err)
		}
		ds := p.(*VLESSProxy).XHTTPOpts.DownloadSettings
		if ds == nil || ds.TLS != nil {
			t.Error("TLS override should inherit the parent TLS flag")
		}
		p, err = Parse(xhttpLink(`{"downloadSettings":{"security":"none","tlsSettings":{`+field+`}}}`), Options{})
		if err != nil {
			t.Fatal(err)
		}
		ds = p.(*VLESSProxy).XHTTPOpts.DownloadSettings
		if ds == nil || ds.TLS == nil || *ds.TLS || ds.Fingerprint != "" || ds.NameCertVerify != "" || ds.ECHOpts != nil {
			t.Error("security=none should ignore download TLS settings")
		}
	}
}

func TestXHTTPDownloadTLSErrors(t *testing.T) {
	for _, tc := range []struct{ field, message string }{
		{`"pinnedPeerCertSha256":"X"`, "pinnedPeerCertSha256 expects a single SHA-256 fingerprint"},
		{`"pinnedPeerCertSha256":["X"]`, "pinnedPeerCertSha256 expects a single SHA-256 fingerprint"},
		{`"verifyPeerCertByName":"X,Y"`, "verifyPeerCertByName expects a single name"},
		{`"echConfigList":"%"`, "invalid echConfigList encoding"},
	} {
		link := xhttpLink(`{"downloadSettings":{"tlsSettings":{` + tc.field + `}}}`)
		requireParseError(t, link, "vless: xhttp: downloadSettings: tlsSettings: "+tc.message)
	}
}

func TestXHTTPPaddingObfsDefaults(t *testing.T) {
	p, err := Parse(xhttpLink(`{"xPaddingObfsMode":true,"xPaddingBytes":"100-200"}`), Options{})
	if err != nil {
		t.Fatal(err)
	}
	xo := p.(*VLESSProxy).XHTTPOpts
	if xo.XPaddingPlacement != "queryInHeader" || xo.XPaddingKey != "x_padding" || xo.XPaddingHeader != "X-Padding" || xo.XPaddingMethod != "repeat-x" {
		t.Fatalf("unexpected defaults: %+v", xo)
	}

	p, err = Parse(xhttpLink(`{"xPaddingObfsMode":true,"xPaddingHeader":"X-Custom","xPaddingKey":"pad","xPaddingPlacement":"header"}`), Options{})
	if err != nil {
		t.Fatal(err)
	}
	xo = p.(*VLESSProxy).XHTTPOpts
	if xo.XPaddingPlacement != "header" || xo.XPaddingKey != "pad" || xo.XPaddingHeader != "X-Custom" || xo.XPaddingMethod != "repeat-x" {
		t.Fatalf("unexpected partial override: %+v", xo)
	}

	p, err = Parse(xhttpLink(`{"xPaddingObfsMode":false,"xPaddingBytes":"100-200"}`), Options{})
	if err != nil {
		t.Fatal(err)
	}
	xo = p.(*VLESSProxy).XHTTPOpts
	if xo.XPaddingPlacement != "" || xo.XPaddingKey != "" || xo.XPaddingHeader != "" || xo.XPaddingMethod != "" {
		t.Fatalf("expected empty padding fields when obfs mode is false: %+v", xo)
	}
}
