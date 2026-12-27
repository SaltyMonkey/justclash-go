package core

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"testing"
)

func TestGzipVerifiedReaderLimit(t *testing.T) {
	for _, tc := range []struct {
		name     string
		members  []string
		corrupt  bool
		overflow bool
	}{
		{"below", []string{"abc"}, false, false},
		{"exact", []string{"abcd"}, false, false},
		{"bad checksum at limit", []string{"abcd"}, true, false},
		{"overflow", []string{"abcde"}, false, true},
		{"extra member", []string{"abcd", "e"}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			for _, data := range tc.members {
				w := gzip.NewWriter(&buf)
				if _, err := io.WriteString(w, data); err != nil {
					t.Fatal(err)
				}
				if err := w.Close(); err != nil {
					t.Fatal(err)
				}
			}
			if tc.corrupt {
				buf.Bytes()[buf.Len()-8] ^= 1
			}
			gz, err := gzip.NewReader(&buf)
			if err != nil {
				t.Fatal(err)
			}
			defer gz.Close()
			r := newGzipVerifiedReader(gz)
			if r.remaining != 74<<20 {
				t.Fatal("unexpected core binary limit")
			}
			r.remaining = 4
			data, err := io.ReadAll(r)
			switch {
			case tc.corrupt:
				if !errors.Is(err, gzip.ErrChecksum) {
					t.Fatalf("expected checksum error, got %v", err)
				}
			case tc.overflow:
				if err == nil || len(data) > 4 {
					t.Fatalf("overflow returned %d bytes, err=%v", len(data), err)
				}
			default:
				if err != nil || string(data) != tc.members[0] {
					t.Fatalf("unexpected result, size=%d err=%v", len(data), err)
				}
			}
		})
	}
}
