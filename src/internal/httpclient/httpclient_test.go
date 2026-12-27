package httpclient

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	fsutil "github.com/SaltyMonkey/justclash-go/src/internal/fsutil"
)

func TestIdleConnTimeout(t *testing.T) {
	client := New(DefaultConfig())
	tr, ok := client.httpClient.Transport.(*http.Transport)
	if !ok || tr.IdleConnTimeout != 30*time.Second {
		t.Fatal("expected a 30-second idle timeout on the default transport")
	}

	for _, timeout := range []time.Duration{0, 7 * time.Second} {
		client = New(Config{IdleConnTimeout: timeout})
		want := timeout
		if want == 0 {
			want = DefaultIdleConnTimeout
		}
		if got := client.httpClient.Transport.(*http.Transport).IdleConnTimeout; got != want {
			t.Fatalf("idle timeout = %v, want %v", got, want)
		}
	}

	custom := &http.Transport{IdleConnTimeout: time.Minute}
	client = New(Config{Transport: custom})
	if client.httpClient.Transport != custom || custom.IdleConnTimeout != time.Minute {
		t.Fatal("caller-supplied transport was replaced or modified")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func newTestResponse(status int, body string, headers http.Header) *http.Response {
	if headers == nil {
		headers = make(http.Header)
	}
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     headers,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestHTTPSOnlyBlocksHTTPAndDowngradeRedirect(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.String() {
		case "https://example.test/downgrade":
			return newTestResponse(http.StatusFound, "", http.Header{
				"Location": []string{"http://example.test/plain"},
			}), nil
		case "https://example.test/redirect-ok":
			return newTestResponse(http.StatusFound, "", http.Header{
				"Location": []string{"https://example.test/final"},
			}), nil
		case "https://example.test/final":
			return newTestResponse(http.StatusOK, "secure", nil), nil
		default:
			return newTestResponse(http.StatusNotFound, "", nil), nil
		}
	})
	client := New(cfg)

	if _, err := client.GetBytes(context.Background(), "http://example.test/plain", nil); !errors.Is(err, ErrInsecureScheme) {
		t.Fatalf("expected ErrInsecureScheme, got %v", err)
	}
	if _, err := client.GetBytes(context.Background(), "https://example.test/downgrade", nil); !errors.Is(err, ErrInsecureRedirect) {
		t.Fatalf("expected ErrInsecureRedirect, got %v", err)
	}

	got, err := client.GetBytes(context.Background(), "https://example.test/redirect-ok", nil)
	if err != nil {
		t.Fatalf("expected HTTPS redirect to succeed, got %v", err)
	}
	if string(got) != "secure" {
		t.Fatalf("got %q, want %q", got, "secure")
	}
}

func TestDownloadToFileAtomicAndStatusError(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxBodyBytes = 8
	cfg.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/ok":
			return newTestResponse(http.StatusOK, "payload", nil), nil
		case "/big":
			return newTestResponse(http.StatusOK, "0123456789", nil), nil
		default:
			return newTestResponse(http.StatusNotFound, "missing", nil), nil
		}
	})
	client := New(cfg)

	dest := filepath.Join(t.TempDir(), "data.bin")
	n, err := client.DownloadToFile(context.Background(), "https://example.test/ok", dest, fsutil.FileModePrivate, nil)
	if err != nil {
		t.Fatalf("DownloadToFile(/ok) failed: %v", err)
	}
	if n != 7 {
		t.Fatalf("written = %d, want 7", n)
	}

	// Non-2xx must return StatusError and keep the existing file intact.
	if _, err := client.DownloadToFile(context.Background(), "https://example.test/missing", dest, fsutil.FileModePrivate, nil); err == nil {
		t.Fatal("expected error for 404")
	} else {
		var statusErr *StatusError
		if !errors.As(err, &statusErr) || statusErr.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404 StatusError, got %v", err)
		}
	}

	// Exceeding MaxBodyBytes must fail and keep the previous content intact.
	if _, err := client.DownloadToFile(context.Background(), "https://example.test/big", dest, fsutil.FileModePrivate, nil); !errors.Is(err, ErrBodyTooLarge) {
		t.Fatalf("expected ErrBodyTooLarge, got %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != "payload" {
		t.Fatalf("existing file was corrupted: %q (err=%v)", got, err)
	}

	destHash := filepath.Join(t.TempDir(), "hash.bin")
	nHash, sum, err := client.DownloadToFileSHA256(context.Background(), "https://example.test/ok", destHash, fsutil.FileModePrivate, nil, nil)
	if err != nil {
		t.Fatalf("DownloadToFileSHA256(/ok) failed: %v", err)
	}
	if nHash != 7 || sum != fsutil.SHA256String("payload") {
		t.Fatalf("DownloadToFileSHA256(/ok) = (%d, %q), want (7, %q)", nHash, sum, fsutil.SHA256String("payload"))
	}
	if _, _, err := client.DownloadToFileSHA256(context.Background(), "https://example.test/big", destHash, fsutil.FileModePrivate, nil, nil); !errors.Is(err, ErrBodyTooLarge) {
		t.Fatalf("expected ErrBodyTooLarge, got %v", err)
	}
	if gotHash, err := os.ReadFile(destHash); err != nil || string(gotHash) != "payload" {
		t.Fatalf("existing hashed file was corrupted: %q (err=%v)", gotHash, err)
	}
}
