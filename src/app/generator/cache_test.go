package generator

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
	"github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

func TestBuildStateUserAgentCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	opts := Options{UserAgentsFile: path}
	st := buildState{opts: opts}
	if st.resolveUserAgent("fixed") != "fixed" || len(st.warnings) != 0 {
		t.Fatal("a fixed User-Agent should not load the catalog")
	}
	wantJC := constants.DisplayName + "/" + constants.Version
	if got := st.resolveUserAgent("__justclash__"); got != wantJC {
		t.Fatalf("unexpected __justclash__ User-Agent: got %q, want %q", got, wantJC)
	}
	if err := os.WriteFile(path, []byte(`["first"]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if st.randomUA() != "first" {
		t.Fatal("expected the original catalog")
	}
	if err := os.WriteFile(path, []byte(`["second"]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if st.resolveUserAgent("__random__") != "first" {
		t.Fatal("catalog changed during generation")
	}
	next := buildState{opts: opts}
	if next.randomUA() != "second" {
		t.Fatal("a new generation should reload the catalog")
	}
}

func TestBuildStateRandomUAProvider(t *testing.T) {
	calls := 0
	st := buildState{opts: Options{RandomUAProvider: func() (string, error) {
		calls++
		return "custom", nil
	}}}
	if st.randomUA() != "custom" || st.randomUA() != "custom" || calls != 2 || len(st.warnings) != 0 {
		t.Fatal("custom random selection should run on every request")
	}
}

func TestBuildStateHWIDCache(t *testing.T) {
	calls := 0
	opts := Options{HWIDProvider: func(context.Context) (HWIDInfo, error) {
		calls++
		return HWIDInfo{HWID: "test", DeviceModel: "model"}, nil
	}}
	st := buildState{ctx: t.Context(), opts: opts}
	sec := &uci.Section{Options: map[string]string{"header_hwid": "spoofed", "header_hwid_custom": "custom"}}
	if !slices.Equal(st.buildProviderHeaders(sec, "")["x-hwid"], []string{"custom"}) || calls != 0 {
		t.Fatal("custom headers should bypass device lookup")
	}
	sec.Set("header_hwid", "real")
	headers := st.buildProviderHeaders(sec, "")
	if !slices.Equal(headers["x-device-model"], []string{"model"}) {
		t.Fatal("expected device headers")
	}
	headers["x-device-model"][0] = "changed"
	sec.Set("header_hwid", "1")
	if !slices.Equal(st.buildProviderHeaders(sec, "")["x-device-model"], []string{"model"}) || calls != 1 {
		t.Fatal("providers should share one lookup while keeping independent headers")
	}
	next := buildState{ctx: t.Context(), opts: opts}
	next.buildProviderHeaders(sec, "")
	if calls != 2 {
		t.Fatal("a new generation should refresh the device info")
	}
}

func TestBuildStateCacheFailures(t *testing.T) {
	calls := 0
	opts := Options{
		UserAgentsFile: filepath.Join(t.TempDir(), "missing.json"),
		HWIDProvider: func(context.Context) (HWIDInfo, error) {
			calls++
			return HWIDInfo{}, errors.New("unavailable")
		},
	}
	for i := 1; i <= 2; i++ {
		st := buildState{ctx: t.Context(), opts: opts}
		for range 3 {
			if st.randomUA() != "" || st.hwidInfo() != (HWIDInfo{}) {
				t.Fatal("unexpected data after a failed lookup")
			}
		}
		if calls != i || len(st.warnings) != 2 {
			t.Fatal("expected one warning per failed lookup per build")
		}
	}
}

func TestBuildProxyProviderOverrideTFO(t *testing.T) {
	cases := []struct {
		name      string
		value     string
		wantField string
		wantNil   bool
		wantVal   bool
	}{
		{name: "unset", value: "", wantNil: true},
		{name: "enable", value: "enable", wantField: `"tfo":true`, wantVal: true},
		{name: "disable", value: "disable", wantField: `"tfo":false`, wantVal: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sec := uci.Section{
				Type:    "proxy_provider",
				Name:    "p1",
				Options: map[string]string{
					"enabled":      "1",
					"name":         "prov1",
					"subscription": "https://example.com/sub",
				},
			}
			if tc.value != "" {
				sec.Set("override_tfo", tc.value)
			}
			st := buildState{ctx: t.Context()}
			_, p, ok := st.buildProxyProvider(&sec)
			if !ok {
				t.Fatal("expected provider to be built")
			}
			raw, err := jsonutil.MarshalCompact(p.Override)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantNil {
				if p.Override.TFO != nil || bytes.Contains(raw, []byte(`"tfo"`)) {
					t.Fatalf("expected tfo to be omitted, got %s", raw)
				}
				return
			}
			if p.Override.TFO == nil || *p.Override.TFO != tc.wantVal || !bytes.Contains(raw, []byte(tc.wantField)) {
				t.Fatalf("expected %s, got %s", tc.wantField, raw)
			}
		})
	}
}
