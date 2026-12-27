package workdir

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
)

func TestLayerHashesJSON(t *testing.T) {
	const current = `{"dns":"d","routing":"r","firewall":"f","core_process":"c"}`
	want := LayerHashes{DNS: "d", Routing: "r", Firewall: "f", CoreProcess: "c"}
	data, err := jsonutil.MarshalCompact(want)
	if err != nil || string(data) != current {
		t.Fatalf("unexpected layer encoding: %s (%v)", data, err)
	}
	got, err := jsonutil.Decode[LayerHashes](data)
	if err != nil || got != want {
		t.Fatalf("layer round trip failed: %+v (%v)", got, err)
	}

	// Old platform-specific keys leave only the renamed layers invalidated.
	const old = `{"dnsmasq":"d","routing":"r","nftables":"f","core_process":"c"}`
	got, err = jsonutil.Decode[LayerHashes]([]byte(old))
	if err != nil || got != (LayerHashes{Routing: "r", CoreProcess: "c"}) {
		t.Fatalf("unexpected legacy layer decoding: %+v (%v)", got, err)
	}
}

func TestStateRoundTripAndReuse(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")
	cfgPath := filepath.Join(dir, "config.json")
	extraPath := filepath.Join(dir, "rulesets.json")

	if err := os.WriteFile(extraPath, []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	fp1, err := ConfigFingerprint("uci-1", "127.0.0.1", extraPath, filepath.Join(dir, "missing.json"))
	if err != nil {
		t.Fatalf("ConfigFingerprint failed: %v", err)
	}
	fp2, err := ConfigFingerprint("uci-1", "127.0.0.1", extraPath, filepath.Join(dir, "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	if fp1 != fp2 {
		t.Fatalf("expected deterministic fingerprint: %q != %q", fp1, fp2)
	}

	st := &State{
		ConfigFingerprint: fp1,
		Layers: LayerHashes{
			DNS:         "h1",
			Routing:     "h2",
			Firewall:    "h3",
			CoreProcess: "h4",
		},
		StaticIPs:       []string{"1.1.1.0/24"},
		StaticSourceIPs: []string{"10.0.0.2/32"},
		IPCIDRRulesets:  []IPCIDRRuleset{{Name: "cf", URL: "https://example.com/cf.list"}},
	}
	if err := SaveState(statePath, st); err != nil {
		t.Fatalf("SaveState failed: %v", err)
	}
	loaded, err := LoadState(statePath)
	if err != nil {
		t.Fatalf("LoadState failed: %v", err)
	}
	if !CanReuseConfig(loaded, cfgPath, fp1) {
		t.Fatal("expected CanReuseConfig=true")
	}
	if CanReuseConfig(loaded, cfgPath, "other-fp") {
		t.Fatal("expected CanReuseConfig=false for mismatched fingerprint")
	}
	if !slices.Equal(loaded.StaticIPs, st.StaticIPs) || loaded.Layers != st.Layers {
		t.Fatalf("unexpected loaded state: %+v", loaded)
	}

	if err := os.WriteFile(extraPath, []byte(`[{"id":"x"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	fp3, err := ConfigFingerprint("uci-1", "127.0.0.1", extraPath, filepath.Join(dir, "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	if fp3 == fp1 {
		t.Fatal("expected fingerprint change when extra file changes")
	}
}

func TestInvalidateState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := SaveState(path, &State{ConfigFingerprint: "A"}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := InvalidateState(path); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("expected missing state, got %v", err)
		}
	}
}

func TestHashValueDeterministic(t *testing.T) {
	type spec struct {
		A int    `json:"a"`
		B string `json:"b"`
	}
	h1, err := HashValue(spec{A: 1, B: "x"})
	if err != nil {
		t.Fatal(err)
	}
	h2, err := HashValue(spec{A: 1, B: "x"})
	if err != nil {
		t.Fatal(err)
	}
	h3, err := HashValue(spec{A: 2, B: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if h1 != h2 || h1 == h3 {
		t.Fatalf("unexpected hashes h1=%s h2=%s h3=%s", h1, h2, h3)
	}
}

func TestPersistentSymlinks(t *testing.T) {
	dir := t.TempDir()
	workRules := filepath.Join(dir, "work", "rules")
	persistRules := filepath.Join(dir, "persist", "rules")
	if err := os.MkdirAll(workRules, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := ApplyPersistentRules(true, workRules, persistRules); err != nil {
		t.Fatalf("ApplyPersistentRules(true) failed: %v", err)
	}
	if target, err := os.Readlink(workRules); err != nil || target != persistRules {
		t.Fatalf("unexpected rules symlink target=%q err=%v", target, err)
	}
	if err := ApplyPersistentRules(false, workRules, persistRules); err != nil {
		t.Fatalf("ApplyPersistentRules(false) failed: %v", err)
	}
	if _, err := os.Lstat(workRules); !os.IsNotExist(err) {
		t.Fatalf("expected rules symlink removed, got err=%v", err)
	}

	workCache := filepath.Join(dir, "work", "cache.db")
	persistCache := filepath.Join(dir, "persist", "cache.db")
	if err := ApplyPersistentCache(true, workCache, persistCache); err != nil {
		t.Fatalf("ApplyPersistentCache(true) failed: %v", err)
	}
	if target, err := os.Readlink(workCache); err != nil || target != persistCache {
		t.Fatalf("unexpected cache symlink target=%q err=%v", target, err)
	}
	if err := ApplyPersistentCache(false, workCache, persistCache); err != nil {
		t.Fatalf("ApplyPersistentCache(false) failed: %v", err)
	}
	if _, err := os.Lstat(workCache); !os.IsNotExist(err) {
		t.Fatalf("expected cache symlink removed, got err=%v", err)
	}
}
