package httpclient

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	fsutil "github.com/SaltyMonkey/justclash-go/src/internal/fsutil"
)

const (
	// DefaultConnectTimeout matches the shell curl connect timeout.
	DefaultConnectTimeout = 15 * time.Second

	// DefaultTLSHandshakeTimeout bounds TLS negotiation time.
	DefaultTLSHandshakeTimeout = 15 * time.Second

	// DefaultResponseHeaderTimeout bounds waiting for response headers.
	DefaultResponseHeaderTimeout = 15 * time.Second

	// DefaultIdleConnTimeout bounds how long unused connections stay in the pool.
	DefaultIdleConnTimeout = 30 * time.Second

	// DefaultTimeout bounds the total duration of a request including body read.
	DefaultTimeout = 2 * time.Minute

	// DefaultMaxRedirects matches net/http's redirect cap.
	DefaultMaxRedirects = 10
)

var (
	// ErrInsecureScheme is returned when an HTTPS-only client receives a non-HTTPS URL.
	ErrInsecureScheme = errors.New("https scheme required")

	// ErrInsecureRedirect is returned when an HTTPS-only client is redirected to a non-HTTPS URL.
	ErrInsecureRedirect = errors.New("redirect to non-https scheme blocked")

	// ErrBodyTooLarge is returned when a response exceeds Config.MaxBodyBytes.
	ErrBodyTooLarge = errors.New("response body exceeds configured limit")
)

// StatusError reports a non-2xx HTTP response.
type StatusError struct {
	URL        string
	StatusCode int
	Status     string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("http %s for %q", e.Status, e.URL)
}

// Config configures a Client instance.
type Config struct {
	HTTPSOnly             bool
	ConnectTimeout        time.Duration
	IdleConnTimeout       time.Duration
	TLSHandshakeTimeout   time.Duration
	ResponseHeaderTimeout time.Duration
	Timeout               time.Duration
	UserAgent             string
	MaxRedirects          int
	MaxBodyBytes          int64
	Transport             http.RoundTripper
}

// DefaultConfig returns a secure default configuration enforcing HTTPS-only requests.
func DefaultConfig() Config {
	return Config{
		HTTPSOnly:             true,
		ConnectTimeout:        DefaultConnectTimeout,
		IdleConnTimeout:       DefaultIdleConnTimeout,
		TLSHandshakeTimeout:   DefaultTLSHandshakeTimeout,
		ResponseHeaderTimeout: DefaultResponseHeaderTimeout,
		Timeout:               DefaultTimeout,
		MaxRedirects:          DefaultMaxRedirects,
	}
}

// Client performs HTTP(S) requests and atomic file downloads with timeouts and redirect checks.
type Client struct {
	httpClient   *http.Client
	httpsOnly    bool
	userAgent    string
	maxBodyBytes int64
}

// New constructs a Client using cfg, filling unset timeouts and redirect limits with defaults.
func New(cfg Config) *Client {
	if cfg.ConnectTimeout <= 0 {
		cfg.ConnectTimeout = DefaultConnectTimeout
	}
	if cfg.TLSHandshakeTimeout <= 0 {
		cfg.TLSHandshakeTimeout = DefaultTLSHandshakeTimeout
	}
	if cfg.ResponseHeaderTimeout <= 0 {
		cfg.ResponseHeaderTimeout = DefaultResponseHeaderTimeout
	}
	if cfg.IdleConnTimeout <= 0 {
		cfg.IdleConnTimeout = DefaultIdleConnTimeout
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}
	if cfg.MaxRedirects <= 0 {
		cfg.MaxRedirects = DefaultMaxRedirects
	}

	transport := cfg.Transport
	if transport == nil {
		dialer := &net.Dialer{
			Timeout:   cfg.ConnectTimeout,
			KeepAlive: 30 * time.Second,
		}
		transport = &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           dialer.DialContext,
			ForceAttemptHTTP2:     true,
			IdleConnTimeout:       cfg.IdleConnTimeout,
			TLSHandshakeTimeout:   cfg.TLSHandshakeTimeout,
			ResponseHeaderTimeout: cfg.ResponseHeaderTimeout,
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
			},
		}
	}

	maxRedirects := cfg.MaxRedirects
	httpsOnly := cfg.HTTPSOnly

	httpClient := &http.Client{
		Transport: transport,
		Timeout:   cfg.Timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}
			if httpsOnly && !strings.EqualFold(req.URL.Scheme, "https") {
				return fmt.Errorf("%w: %s", ErrInsecureRedirect, req.URL.Scheme)
			}
			return nil
		},
	}

	return &Client{
		httpClient:   httpClient,
		httpsOnly:    httpsOnly,
		userAgent:    cfg.UserAgent,
		maxBodyBytes: cfg.MaxBodyBytes,
	}
}

// Do sends an HTTP request and verifies a 2xx status code.
// On success the caller is responsible for closing resp.Body.
func (c *Client) Do(ctx context.Context, method, rawURL string, headers map[string]string) (*http.Response, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" {
		return nil, fmt.Errorf("invalid url %q", rawURL)
	}
	if c.httpsOnly && !strings.EqualFold(parsed.Scheme, "https") {
		return nil, fmt.Errorf("%w: %s", ErrInsecureScheme, parsed.Scheme)
	}

	req, err := http.NewRequestWithContext(ctx, method, parsed.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("build request for %q: %w", rawURL, err)
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request %q: %w", rawURL, err)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		_ = resp.Body.Close()
		return nil, &StatusError{
			URL:        rawURL,
			StatusCode: resp.StatusCode,
			Status:     resp.Status,
		}
	}
	return resp, nil
}

// CloseIdleConnections closes idle keep-alive connections on the underlying transport.
func (c *Client) CloseIdleConnections() {
	if c != nil && c.httpClient != nil {
		c.httpClient.CloseIdleConnections()
	}
}

// WithBodyLimit shares the existing transport without relaxing a stricter client limit.
func (c Client) WithBodyLimit(limit int64) *Client {
	if limit > 0 && (c.maxBodyBytes <= 0 || limit < c.maxBodyBytes) {
		c.maxBodyBytes = limit
	}
	return &c
}

// GetBytes fetches rawURL into memory, enforcing Config.MaxBodyBytes when positive.
func (c *Client) GetBytes(ctx context.Context, rawURL string, headers map[string]string) ([]byte, error) {
	resp, err := c.Do(ctx, http.MethodGet, rawURL, headers)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	reader := c.limitReader(resp.Body)
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("read response from %q: %w", rawURL, err)
	}
	return data, nil
}

// DownloadToFile streams rawURL into destPath atomically using fsutil.WriteReaderAtomic.
// On error, any existing file at destPath is left unchanged.
func (c *Client) DownloadToFile(ctx context.Context, rawURL, destPath string, perm os.FileMode, headers map[string]string) (int64, error) {
	return c.DownloadToFileValidated(ctx, rawURL, destPath, perm, headers, nil)
}

// DownloadToFileValidated streams rawURL into a sibling temp file, runs optional validate on
// that temp file before renaming it to destPath, and leaves destPath unchanged on any error.
func (c *Client) DownloadToFileValidated(ctx context.Context, rawURL, destPath string, perm os.FileMode, headers map[string]string, validate func(string) error) (int64, error) {
	written, _, err := c.downloadToFile(ctx, rawURL, destPath, perm, headers, validate, false)
	return written, err
}

// DownloadToFileSHA256 streams rawURL into destPath atomically and returns its lowercase hex SHA-256.
// On error, any existing file at destPath is left unchanged.
func (c *Client) DownloadToFileSHA256(ctx context.Context, rawURL, destPath string, perm os.FileMode, headers map[string]string, validate func(string) error) (int64, string, error) {
	return c.downloadToFile(ctx, rawURL, destPath, perm, headers, validate, true)
}

func (c *Client) downloadToFile(ctx context.Context, rawURL, destPath string, perm os.FileMode, headers map[string]string, validate func(string) error, hashSHA256 bool) (int64, string, error) {
	resp, err := c.Do(ctx, http.MethodGet, rawURL, headers)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()

	reader := c.limitReader(resp.Body)
	var h hash.Hash
	if hashSHA256 {
		h = sha256.New()
		reader = io.TeeReader(reader, h)
	}
	written, err := fsutil.WriteReaderAtomicValidated(destPath, reader, perm, validate)
	if err != nil {
		return 0, "", fmt.Errorf("download %q to %q: %w", rawURL, destPath, err)
	}
	if h == nil {
		return written, "", nil
	}
	return written, hex.EncodeToString(h.Sum(nil)), nil
}

func (c *Client) limitReader(r io.Reader) io.Reader {
	if c.maxBodyBytes <= 0 {
		return r
	}
	return &maxBytesReader{r: r, remaining: c.maxBodyBytes}
}

type maxBytesReader struct {
	r         io.Reader
	remaining int64
}

func (m *maxBytesReader) Read(p []byte) (int, error) {
	if m.remaining <= 0 {
		var probe [1]byte
		n, err := m.r.Read(probe[:])
		if n > 0 {
			return 0, ErrBodyTooLarge
		}
		if err != nil {
			return 0, err
		}
		return 0, io.EOF
	}
	if int64(len(p)) > m.remaining {
		p = p[:m.remaining]
	}
	n, err := m.r.Read(p)
	m.remaining -= int64(n)
	return n, err
}
