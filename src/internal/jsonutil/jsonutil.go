package jsonutil

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// Decode unmarshals a single JSON value from data into T, rejecting trailing tokens.
func Decode[T any](data []byte) (T, error) {
	var zero T
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		return zero, fmt.Errorf("decode json: %w", err)
	}
	return value, nil
}

// DecodeFile streams path through json.UnmarshalRead into T, rejecting trailing tokens.
func DecodeFile[T any](path string) (T, error) {
	var zero T
	f, err := os.Open(path)
	if err != nil {
		return zero, fmt.Errorf("read json file %q: %w", path, err)
	}
	defer f.Close()
	return DecodeReader[T](f)
}

// DecodeReader consumes one JSON value and rejects any trailing data.
func DecodeReader[T any](r io.Reader) (T, error) {
	var zero T
	var value T
	if err := json.UnmarshalRead(r, &value); err != nil {
		return zero, fmt.Errorf("decode json: %w", err)
	}
	return value, nil
}

// DecodeObject decodes data into a non-nil JSON object map.
func DecodeObject(data []byte) (map[string]any, error) {
	obj, err := Decode[map[string]any](data)
	if err != nil {
		return nil, err
	}
	if obj == nil {
		return nil, errors.New("decode json object: expected object, got null")
	}
	return obj, nil
}

// countingWriter tracks payload bytes written by MarshalWrite.
type countingWriter struct {
	dst io.Writer
	n   int
}

func (w *countingWriter) Write(p []byte) (int, error) {
	n, err := w.dst.Write(p)
	w.n += n
	if err != nil {
		return n, err
	}
	if n != len(p) {
		return n, io.ErrShortWrite
	}
	return n, nil
}

// EncodeCompact writes compact JSON deterministically without HTML escaping or a trailing newline.
func EncodeCompact(w io.Writer, v any) (int, error) {
	out := countingWriter{dst: w}
	if err := json.MarshalWrite(&out, v, json.Deterministic(true)); err != nil {
		return out.n, fmt.Errorf("marshal compact json: %w", err)
	}
	return out.n, nil
}

// MarshalCompact encodes v as compact deterministic JSON without HTML escaping.
func MarshalCompact(v any) ([]byte, error) {
	out, err := json.Marshal(v, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("marshal compact json: %w", err)
	}
	return out, nil
}

// MarshalIndent encodes v as indented deterministic JSON using spaces without HTML escaping.
func MarshalIndent(v any, spaces int) ([]byte, error) {
	if spaces < 0 {
		return nil, fmt.Errorf("marshal indented json: invalid indent %d", spaces)
	}
	out, err := json.Marshal(v, json.Deterministic(true), jsontext.WithIndent(strings.Repeat(" ", spaces)))
	if err != nil {
		return nil, fmt.Errorf("marshal indented json: %w", err)
	}
	return out, nil
}

// Compact validates and compacts raw JSON bytes.
func Compact(data []byte) ([]byte, error) {
	v := jsontext.Value(data).Clone()
	if err := v.Compact(); err != nil {
		return nil, fmt.Errorf("compact json: %w", err)
	}
	return v, nil
}

// Format validates and pretty-prints raw JSON bytes using the specified space indentation.
func Format(data []byte, spaces int) ([]byte, error) {
	if spaces < 0 {
		return nil, fmt.Errorf("format json: invalid indent %d", spaces)
	}
	v := jsontext.Value(data).Clone()
	if err := v.Indent(jsontext.WithIndent(strings.Repeat(" ", spaces))); err != nil {
		return nil, fmt.Errorf("format json: %w", err)
	}
	return v, nil
}
