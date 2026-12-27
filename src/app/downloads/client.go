// Package downloads configures the shared HTTP client for application downloads.
package downloads

import (
	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	"github.com/SaltyMonkey/justclash-go/src/internal/httpclient"
)

func NewClient() *httpclient.Client {
	cfg := httpclient.DefaultConfig()
	cfg.ConnectTimeout = policy.HTTPConnectTimeout
	cfg.TLSHandshakeTimeout = policy.HTTPTLSHandshakeTimeout
	cfg.ResponseHeaderTimeout = policy.HTTPResponseHeaderTimeout
	cfg.IdleConnTimeout = policy.HTTPIdleConnTimeout
	cfg.Timeout = policy.HTTPTimeout
	cfg.MaxRedirects = policy.MaxHTTPRedirects
	return httpclient.New(cfg)
}
