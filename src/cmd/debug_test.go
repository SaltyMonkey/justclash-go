package cmd

import (
	"bytes"
	"encoding/json/v2"
	"testing"
)

func TestDebugParseURI(t *testing.T) {
	var out bytes.Buffer
	root := NewRootCommand()
	root.SetOut(&out)
	root.SetArgs([]string{"debug", "parse", "uri", "--name", "direct1", "--url", "direct://"})

	if err := root.Execute(); err != nil {
		t.Fatalf("debug parse uri failed: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON output %q: %v", out.String(), err)
	}
	if got["name"] != "direct1" || got["type"] != "direct" {
		t.Fatalf("unexpected proxy JSON: %+v", got)
	}
}

func TestDebugParseMieruWarning(t *testing.T) {
	var out, diag bytes.Buffer
	root := NewRootCommand()
	root.SetOut(&out)
	root.SetErr(&diag)
	root.SetArgs([]string{"debug", "parse", "uri", "--url", "mierus://X:Y@Z?port=10&port=20&protocol=tcp&protocol=udp"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || got["port"] != float64(10) || got["transport"] != "TCP" {
		t.Error("expected a single JSON object for the first Mieru pair")
	}
	if diag.String() != "warning: mierus: multiple port/protocol pairs, using only the first pair\n" {
		t.Error("expected one sanitized warning on stderr")
	}
}

func TestDebugParseProvider(t *testing.T) {
	var out, errBuf bytes.Buffer
	root := NewRootCommand()
	root.SetOut(&out)
	root.SetErr(&errBuf)
	root.SetArgs([]string{"debug", "parse", "provider", "--name", "sub1", "--url", "https://example.com/sub"})

	if err := root.Execute(); err != nil {
		t.Fatalf("debug parse provider failed: %v", err)
	}
	var got map[string]map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON output %q: %v", out.String(), err)
	}
	prov, ok := got["sub1"]
	if !ok {
		t.Fatalf("missing provider key sub1: %+v", got)
	}
	if prov["type"] != "http" || prov["url"] != "https://example.com/sub" {
		t.Fatalf("unexpected provider JSON: %+v", prov)
	}
}

func TestDebugParseGroup(t *testing.T) {
	var out bytes.Buffer
	root := NewRootCommand()
	root.SetOut(&out)
	root.SetArgs([]string{"debug", "parse", "group", "--name", "streaming"})

	if err := root.Execute(); err != nil {
		t.Fatalf("debug parse group failed: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON output %q: %v", out.String(), err)
	}
	if got["name"] != "streaming" || got["type"] != "select" {
		t.Fatalf("unexpected group JSON: %+v", got)
	}
}
