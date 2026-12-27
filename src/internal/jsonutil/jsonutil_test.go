package jsonutil

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestDecodeAndDecodeFile(t *testing.T) {
	type sample struct {
		Name string `json:"name"`
		Port int    `json:"port"`
	}

	got, err := Decode[sample]([]byte(`{"name":"mihomo","port":9090}`))
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	if got.Name != "mihomo" || got.Port != 9090 {
		t.Fatalf("unexpected decoded value: %+v", got)
	}

	if _, err := Decode[sample]([]byte(`{"name":"a"} {"name":"b"}`)); err == nil {
		t.Fatal("expected error for trailing JSON data")
	}

	file := filepath.Join(t.TempDir(), "sample.json")
	if err := os.WriteFile(file, []byte(`{"name":"core","port":7893}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fromFile, err := DecodeFile[sample](file)
	if err != nil {
		t.Fatalf("DecodeFile failed: %v", err)
	}
	if fromFile.Name != "core" || fromFile.Port != 7893 {
		t.Fatalf("unexpected file decoded value: %+v", fromFile)
	}

	trailingFile := filepath.Join(t.TempDir(), "trailing.json")
	if err := os.WriteFile(trailingFile, []byte(`{"name":"a"} {"name":"b"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeFile[sample](trailingFile); err == nil {
		t.Fatal("expected DecodeFile error for trailing JSON data")
	}
}

func TestDecodeObjectRejectsNullAndArray(t *testing.T) {
	if _, err := DecodeObject([]byte(`null`)); err == nil {
		t.Fatal("expected error for null")
	}
	if _, err := DecodeObject([]byte(`[1,2,3]`)); err == nil {
		t.Fatal("expected error for array")
	}
	obj, err := DecodeObject([]byte(`{"ok":true}`))
	if err != nil {
		t.Fatalf("DecodeObject failed: %v", err)
	}
	if obj["ok"] != true {
		t.Fatalf("unexpected object: %+v", obj)
	}
}

func TestMarshalCompactAndIndentNoHTMLEscape(t *testing.T) {
	payload := map[string]any{"url": "https://example.com/?a=1&b=2"}

	compact, err := MarshalCompact(payload)
	if err != nil {
		t.Fatalf("MarshalCompact failed: %v", err)
	}
	wantCompact := `{"url":"https://example.com/?a=1&b=2"}`
	if string(compact) != wantCompact {
		t.Fatalf("MarshalCompact() = %q, want %q", compact, wantCompact)
	}

	indented, err := MarshalIndent(payload, 2)
	if err != nil {
		t.Fatalf("MarshalIndent failed: %v", err)
	}
	wantIndented := "{\n  \"url\": \"https://example.com/?a=1&b=2\"\n}"
	if string(indented) != wantIndented {
		t.Fatalf("MarshalIndent() = %q, want %q", indented, wantIndented)
	}
}

func TestEncodeCompact(t *testing.T) {
	payload := []string{"<sample>&", "one\ntwo"}
	const want = `["<sample>&","one\ntwo"]`
	var buf bytes.Buffer
	n, err := EncodeCompact(&buf, payload)
	if err != nil || n != len(want) || buf.String() != want {
		t.Fatalf("EncodeCompact wrote %d bytes, err=%v, unexpected compact output", n, err)
	}

	var short [5]byte
	n, err = EncodeCompact(&fixedWriter{buf: short[:]}, payload)
	if n != len(short) || !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("short write returned (%d, %v)", n, err)
	}
}

type fixedWriter struct{ buf []byte }

func (w *fixedWriter) Write(p []byte) (int, error) {
	return copy(w.buf, p), nil
}

func TestCompactAndFormat(t *testing.T) {
	raw := []byte("{\n  \"a\": 1,\n  \"b\": [2, 3]\n}\n")

	compact, err := Compact(raw)
	if err != nil {
		t.Fatalf("Compact failed: %v", err)
	}
	if string(compact) != `{"a":1,"b":[2,3]}` {
		t.Fatalf("unexpected Compact output: %q", compact)
	}

	formatted, err := Format(compact, 2)
	if err != nil {
		t.Fatalf("Format failed: %v", err)
	}
	want := "{\n  \"a\": 1,\n  \"b\": [\n    2,\n    3\n  ]\n}"
	if string(formatted) != want {
		t.Fatalf("Format() = %q, want %q", formatted, want)
	}
}
