package unixhttp

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"
)

func TestDoAndStream(t *testing.T) {
	sockPath := filepath.Join(t.TempDir(), "test.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /value", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "42 ")
	})
	mux.HandleFunc("GET /trailing", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "42 43")
	})
	mux.HandleFunc("POST /echo", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", got)
		}
		body, _ := io.ReadAll(r.Body)
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write(body)
	})
	mux.HandleFunc("GET /big", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	})
	mux.HandleFunc("GET /stream", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("line1\n"))
	})
	mux.HandleFunc("GET /fail", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusBadGateway)
	})
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		_ = srv.Close()
		_ = ln.Close()
	})

	ctx := context.Background()
	if got, err := DoDecode[int](ctx, sockPath, "/value", time.Second, 3, 0); err != nil || got != 42 {
		t.Fatalf("exact limit: got %d, err=%v", got, err)
	}
	if got, err := DoDecode[int](ctx, sockPath, "/value", time.Second, 2, 0); err == nil || got != 0 {
		t.Fatal("accepted oversized JSON with trailing whitespace")
	}
	if _, err := DoDecode[int](ctx, sockPath, "/trailing", time.Second, 16, 0); err == nil {
		t.Fatal("accepted two JSON values")
	}
	var responseErr *StatusError
	if _, err := DoDecode[int](ctx, sockPath, "/fail", time.Second, 64, 0); !errors.As(err, &responseErr) || responseErr.Code != http.StatusBadGateway || responseErr.Message != "nope" {
		t.Fatalf("unexpected HTTP error: %v", err)
	}
	if _, err := DoDecode[int](ctx, sockPath, "/fail", time.Second, 64, 2); !errors.As(err, &responseErr) || responseErr.Message != "no" {
		t.Fatal("expected the explicit error body limit to be applied")
	}
	code, body, err := Do(ctx, sockPath, http.MethodPost, "/echo", []byte(`{"ok":true}`), 2*time.Second, 1024)
	if err != nil || code != http.StatusAccepted || string(body) != `{"ok":true}` {
		t.Fatalf("Do(/echo) = (%d, %q, %v)", code, body, err)
	}

	if _, _, err := Do(ctx, sockPath, http.MethodGet, "/big", nil, 2*time.Second, 4); err == nil {
		t.Fatal("expected size limit error for /big")
	}

	var gotLine string
	if err := Stream(ctx, sockPath, "/stream", 2*time.Second, 128, func(r *bufio.Reader) error {
		var readErr error
		gotLine, readErr = r.ReadString('\n')
		return readErr
	}); err != nil || gotLine != "line1\n" {
		t.Fatalf("Stream(/stream) = (%q, %v)", gotLine, err)
	}

	err = Stream(ctx, sockPath, "/fail", 2*time.Second, 128, func(*bufio.Reader) error { return nil })
	var stErr *StatusError
	if !errors.As(err, &stErr) || stErr.Code != http.StatusBadGateway || stErr.Message != "nope" {
		t.Fatalf("Stream(/fail) err = %v, want StatusError 502 nope", err)
	}
}
