package unixhttp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
)

const defaultMaxErrorBytes = 4 << 10

// StatusError reports an unexpected HTTP status returned over a Unix domain socket.
type StatusError struct {
	Code    int
	Message string
}

func (e *StatusError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("HTTP %d: %s", e.Code, e.Message)
	}
	return fmt.Sprintf("HTTP %d", e.Code)
}

// NewStatusError creates a StatusError with trimmed body text.
func NewStatusError(code int, body []byte) *StatusError {
	return &StatusError{
		Code:    code,
		Message: strings.TrimSpace(string(body)),
	}
}

// NewClient returns an *http.Client that dials socketPath over a Unix domain socket,
// along with a cleanup function that closes idle connections.
func NewClient(socketPath string, timeout time.Duration) (*http.Client, func()) {
	transport := &http.Transport{
		DialContext: func(dialCtx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(dialCtx, "unix", socketPath)
		},
	}
	client := &http.Client{Transport: transport, Timeout: timeout}
	return client, transport.CloseIdleConnections
}

// Do sends an HTTP request over socketPath and reads up to maxRespBytes from the response.
// Non-2xx status codes are returned without error so callers can enforce endpoint-specific rules.
func Do(ctx context.Context, socketPath, method, path string, body []byte, timeout time.Duration, maxRespBytes int64) (int, []byte, error) {
	var data []byte
	code, err := do(ctx, socketPath, method, path, body, timeout, maxRespBytes, func(_ int, r io.Reader) error {
		var err error
		data, err = io.ReadAll(r)
		return err
	})
	if err != nil {
		return code, nil, err
	}
	return code, data, nil
}

// DoDecode issues a GET and decodes a single JSON value directly from the response.
func DoDecode[T any](ctx context.Context, socketPath, path string, timeout time.Duration, maxRespBytes, maxErrBytes int64) (T, error) {
	if maxErrBytes <= 0 {
		maxErrBytes = defaultMaxErrorBytes
	}
	var result T
	_, err := do(ctx, socketPath, http.MethodGet, path, nil, timeout, maxRespBytes, func(code int, r io.Reader) error {
		if code != http.StatusOK {
			msg, err := io.ReadAll(io.LimitReader(r, maxErrBytes))
			if err != nil {
				return err
			}
			return NewStatusError(code, msg)
		}
		var err error
		result, err = jsonutil.DecodeReader[T](r)
		return err
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return result, nil
}

func do(ctx context.Context, socketPath, method, path string, body []byte, timeout time.Duration, maxRespBytes int64, read func(int, io.Reader) error) (int, error) {
	if socketPath == "" {
		return 0, errors.New("unix socket path is empty")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx := ctx
	var cancel context.CancelFunc
	if timeout > 0 {
		reqCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	client, cleanup := NewClient(socketPath, timeout)
	defer cleanup()

	var bodyReader io.Reader
	if len(body) > 0 {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, "http://localhost"+path, bodyReader)
	if err != nil {
		return 0, fmt.Errorf("build request %s %s: %w", method, path, err)
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("request %s via %q: %w", path, socketPath, err)
	}
	defer resp.Body.Close()

	var reader io.Reader = resp.Body
	limited := io.LimitedReader{R: reader, N: maxRespBytes + 1}
	if maxRespBytes > 0 {
		reader = &limited
	}
	err = read(resp.StatusCode, reader)
	if maxRespBytes > 0 && limited.N == 0 {
		return resp.StatusCode, fmt.Errorf("response for %s exceeds %d bytes", path, maxRespBytes)
	}
	if err != nil {
		return resp.StatusCode, fmt.Errorf("read response for %s: %w", path, err)
	}
	return resp.StatusCode, nil
}

// Stream opens a GET request over socketPath and calls fn with a buffered reader on HTTP 200.
// When timeout is 0, no timeout is applied and ctx controls the stream lifetime.
func Stream(ctx context.Context, socketPath, path string, timeout time.Duration, maxErrBytes int64, fn func(*bufio.Reader) error) error {
	if socketPath == "" {
		return errors.New("unix socket path is empty")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx := ctx
	var cancel context.CancelFunc
	if timeout > 0 {
		reqCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	client, cleanup := NewClient(socketPath, 0)
	defer cleanup()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, "http://localhost"+path, nil)
	if err != nil {
		return fmt.Errorf("build stream request %s: %w", path, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("stream %s via %q: %w", path, socketPath, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var errBody []byte
		if maxErrBytes > 0 {
			errBody, _ = io.ReadAll(io.LimitReader(resp.Body, maxErrBytes))
		}
		return NewStatusError(resp.StatusCode, errBody)
	}
	return fn(bufio.NewReader(resp.Body))
}
