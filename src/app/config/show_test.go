package config

import (
	"encoding/json/jsontext"
	"strings"
	"testing"
)

func TestRedactMihomoConfigNestedValues(t *testing.T) {
	const input = `{"items":[{"SeRvEr":{"a":1,"b":null,"c":[1,2]},"id":9007199254740993}],"ntp":{"server":"<keep>"},"users":[{},null]}`
	const want = `{"items":[{"SeRvEr":{"a":"***REDACTED***","b":null,"c":["***REDACTED***","***REDACTED***"]},"id":9007199254740993}],"ntp":{"server":"<keep>"},"users":["***REDACTED***","***REDACTED***"]}`
	raw := []byte(input)
	out, err := RedactMihomoConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != input {
		t.Fatal("redaction modified the input bytes")
	}
	compact := jsontext.Value(out).Clone()
	if err := compact.Compact(); err != nil {
		t.Fatal(err)
	}
	if string(compact) != want {
		t.Fatal("nested redaction changed masking, number precision or escaping")
	}
}

func TestRedactMihomoConfigPreservesOrderAndRejectsTrailingData(t *testing.T) {
	const input = `{"z":1,"a":{"k2":"v2","k1":"v1"},"SeRvEr":{"z":1,"b":null,"a":[1,{"nested":[true,false]}]},"emptyObj":{},"emptyArr":[],"users":[{},"x",null],"tag":"a<b>c&d"}`
	const want = `{
  "z": 1,
  "a": {
    "k2": "v2",
    "k1": "v1"
  },
  "SeRvEr": {
    "z": "***REDACTED***",
    "b": null,
    "a": [
      "***REDACTED***",
      "***REDACTED***"
    ]
  },
  "emptyObj": {},
  "emptyArr": [],
  "users": [
    "***REDACTED***",
    "***REDACTED***",
    "***REDACTED***"
  ],
  "tag": "a<b>c&d"
}`
	out, err := RedactMihomoConfig([]byte(input))
	if err != nil {
		t.Fatalf("RedactMihomoConfig failed: %v", err)
	}
	if string(out) != want {
		t.Fatalf("output mismatch:\ngot:\n%s\nwant:\n%s", string(out), want)
	}
	for _, bad := range []string{
		"",
		"   ",
		`{"a":1} {"b":2}`,
		`{"a":1} trailing`,
		`{"users":[{"a":1}]`,
		`{"a":1,}`,
		`}`,
	} {
		if _, err := RedactMihomoConfig([]byte(bad)); err == nil {
			t.Errorf("expected error for %q, got nil", bad)
		}
	}
}

func BenchmarkRedactMihomoConfig(b *testing.B) {
	const item = `{"name":"sample","server":"value","options":{"items":[1,2,3]}}`
	raw := []byte(`{"proxies":[` + strings.Repeat(item+",", 999) + item + "]}")
	b.ReportAllocs()
	for b.Loop() {
		if _, err := RedactMihomoConfig(raw); err != nil {
			b.Fatal(err)
		}
	}
}
