package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
	unixhttp "github.com/SaltyMonkey/justclash-go/src/internal/unixhttp"
)

const compatibleVehicleType = "Compatible"

// ProviderUpdateResult records the outcome of refreshing one Mihomo proxy or rule provider.
type ProviderUpdateResult struct {
	Kind string
	Name string
	Err  error
}

// ReloadViaUnixSocket instructs a running Mihomo instance to hot-reload configPath
// via PUT /configs?force=true over its external-controller-unix socket.
func ReloadViaUnixSocket(ctx context.Context, socketPath, configPath string) error {
	if configPath == "" {
		return errors.New("mihomo config path is empty")
	}
	payload, err := jsonutil.MarshalCompact(struct {
		Path string `json:"path"`
	}{Path: configPath})
	if err != nil {
		return err
	}
	_, err = doUnixRequest(ctx, socketPath, http.MethodPut, "/configs?force=true", payload, policy.ReloadHTTPTimeout, policy.MaxAPIActionBytes)
	if err != nil {
		return fmt.Errorf("reload mihomo: %w", err)
	}
	return nil
}

// CheckHealth verifies Mihomo responds on its Unix socket via GET /version.
func CheckHealth(ctx context.Context, socketPath string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = policy.RuntimeHTTPTimeout
	}
	_, err := doUnixRequest(ctx, socketPath, http.MethodGet, "/version", nil, timeout, policy.MaxAPIActionBytes)
	if err != nil {
		return fmt.Errorf("mihomo health check: %w", err)
	}
	return nil
}

type versionResponse struct {
	Version string `json:"version"`
}

// ReadRuntimeVersion queries GET /version on Mihomo's Unix socket and returns the reported version string.
func ReadRuntimeVersion(ctx context.Context, socketPath string, timeout time.Duration) (string, error) {
	if timeout <= 0 {
		timeout = policy.RuntimeHTTPTimeout
	}
	parsed, err := unixhttp.DoDecode[versionResponse](ctx, socketPath, "/version", timeout, policy.MaxAPIActionBytes, policy.MaxSocketErrorBytes)
	if err != nil {
		return "", fmt.Errorf("mihomo version check: %w", err)
	}
	return parsed.Version, nil
}

// FlushDNSCache clears Mihomo's DNS cache via POST /cache/dns/flush.
func FlushDNSCache(ctx context.Context, socketPath string) error {
	_, err := doUnixRequest(ctx, socketPath, http.MethodPost, "/cache/dns/flush", nil, policy.RuntimeHTTPTimeout, policy.MaxAPIActionBytes)
	if err != nil {
		return fmt.Errorf("flush DNS cache: %w", err)
	}
	return nil
}

// FlushFakeIPCache clears Mihomo's Fake-IP mapping cache via POST /cache/fakeip/flush.
func FlushFakeIPCache(ctx context.Context, socketPath string) error {
	_, err := doUnixRequest(ctx, socketPath, http.MethodPost, "/cache/fakeip/flush", nil, policy.RuntimeHTTPTimeout, policy.MaxAPIActionBytes)
	if err != nil {
		return fmt.Errorf("flush Fake-IP cache: %w", err)
	}
	return nil
}

// CloseAllConnections closes every active connection in Mihomo via DELETE /connections.
func CloseAllConnections(ctx context.Context, socketPath string) error {
	_, err := doUnixRequest(ctx, socketPath, http.MethodDelete, "/connections", nil, policy.RuntimeHTTPTimeout, policy.MaxAPIActionBytes)
	if err != nil {
		return fmt.Errorf("close all connections: %w", err)
	}
	return nil
}

type providerListResponse struct {
	Providers map[string]struct {
		VehicleType string `json:"vehicleType"`
	} `json:"providers"`
}

// UpdateProviders refreshes all non-Compatible proxy providers and all rule providers
// exposed by Mihomo over its unix control socket.
func UpdateProviders(ctx context.Context, socketPath string) ([]ProviderUpdateResult, error) {
	type target struct {
		kind   string
		list   string
		prefix string
		skipFn func(vehicleType string) bool
	}
	targets := []target{
		{
			kind:   "proxy",
			list:   "/providers/proxies",
			prefix: "/providers/proxies/",
			skipFn: func(vt string) bool { return strings.EqualFold(vt, compatibleVehicleType) },
		},
		{
			kind:   "rule",
			list:   "/providers/rules",
			prefix: "/providers/rules/",
		},
	}

	var results []ProviderUpdateResult
	var failed int
	for _, t := range targets {
		parsed, err := unixhttp.DoDecode[providerListResponse](ctx, socketPath, t.list, policy.RuntimeHTTPTimeout, policy.MaxAPIListBodyBytes, policy.MaxSocketErrorBytes)
		if err != nil {
			return results, fmt.Errorf("list %s providers: %w", t.kind, err)
		}
		names := make([]string, 0, len(parsed.Providers))
		for name, info := range parsed.Providers {
			if name == "" {
				continue
			}
			if t.skipFn != nil && t.skipFn(info.VehicleType) {
				continue
			}
			names = append(names, name)
		}
		slices.Sort(names)

		for _, name := range names {
			_, putErr := doUnixRequest(ctx, socketPath, http.MethodPut, t.prefix+url.PathEscape(name), nil, policy.ProviderUpdateTimeout, policy.MaxAPIActionBytes)
			if putErr != nil {
				failed++
			}
			results = append(results, ProviderUpdateResult{
				Kind: t.kind,
				Name: name,
				Err:  putErr,
			})
		}
	}

	if failed > 0 {
		return results, fmt.Errorf("%d provider update(s) failed", failed)
	}
	return results, nil
}

func doUnixRequest(ctx context.Context, socketPath, method, path string, body []byte, timeout time.Duration, maxRespBytes int64) ([]byte, error) {
	if socketPath == "" {
		return nil, errors.New("mihomo unix socket path is empty")
	}
	status, respBody, err := unixhttp.Do(ctx, socketPath, method, path, body, timeout, maxRespBytes)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK && status != http.StatusNoContent {
		return nil, unixhttp.NewStatusError(status, respBody)
	}
	return respBody, nil
}
