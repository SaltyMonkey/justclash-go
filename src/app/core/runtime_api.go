package core

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
	unixhttp "github.com/SaltyMonkey/justclash-go/src/internal/unixhttp"
)

// ProxyInfo describes a Mihomo proxy or proxy group returned by GET /proxies.
type ProxyInfo struct {
	Name  string
	Type  string
	Now   string
	All   []string
	Delay int
}

// ConnectionMetadata contains endpoint metadata for an active Mihomo connection.
type ConnectionMetadata struct {
	Network           string `json:"network"`
	Type              string `json:"type"`
	SourceIP          string `json:"sourceIP"`
	SourcePort        string `json:"sourcePort"`
	DestinationIP     string `json:"destinationIP"`
	DestinationPort   string `json:"destinationPort"`
	RemoteDestination string `json:"remoteDestination"`
	Host              string `json:"host"`
}

// ConnectionInfo represents a single active connection entry from GET /connections.
type ConnectionInfo struct {
	ID          string             `json:"id"`
	Upload      int64              `json:"upload"`
	Download    int64              `json:"download"`
	Rule        string             `json:"rule"`
	RulePayload string             `json:"rulePayload"`
	Chains      []string           `json:"chains"`
	Metadata    ConnectionMetadata `json:"metadata"`
}

// ConnectionSnapshot represents GET /connections response totals and active rows.
type ConnectionSnapshot struct {
	Connections   []ConnectionInfo `json:"connections"`
	UploadTotal   int64            `json:"uploadTotal"`
	DownloadTotal int64            `json:"downloadTotal"`
}

// MemorySnapshot represents one frame from Mihomo's GET /memory stream.
type MemorySnapshot struct {
	InUse   int64 `json:"inuse"`
	OSLimit int64 `json:"oslimit"`
}

// TrafficSnapshot represents one frame from Mihomo's GET /traffic stream.
type TrafficSnapshot struct {
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}

// SubscriptionInfo holds optional subscription-userinfo quota and expiration metadata from Mihomo.
type SubscriptionInfo struct {
	Upload   int64 `json:"Upload"`
	Download int64 `json:"Download"`
	Total    int64 `json:"Total"`
	Expire   int64 `json:"Expire"`
}

// ProviderInfo describes a Mihomo proxy or rule provider.
type ProviderInfo struct {
	Kind         string
	Name         string
	VehicleType  string
	Behavior     string
	Format       string
	Count        int
	UpdatedAt    string
	Subscription *SubscriptionInfo
}

// RuleInfo describes a single active Mihomo rule returned by GET /rules.
type RuleInfo struct {
	Index    int
	Type     string `json:"type"`
	Payload  string `json:"payload"`
	Proxy    string `json:"proxy"`
	Disabled bool   `json:"disabled"`
}

// LogEntry represents one NDJSON record from Mihomo's GET /logs stream.
type LogEntry struct {
	Type    string `json:"type"`
	Payload string `json:"payload"`
}

type delayResponse struct {
	Delay int `json:"delay"`
}

type connectionCountResponse struct {
	Count int `json:"count"`
}

type proxiesResponse struct {
	Proxies map[string]struct {
		Type    string          `json:"type"`
		Now     string          `json:"now"`
		All     []string        `json:"all"`
		History []delayResponse `json:"history"`
	} `json:"proxies"`
}

// ListProxies returns all Mihomo proxies and groups sorted by name.
func ListProxies(ctx context.Context, socketPath string) ([]ProxyInfo, error) {
	parsed, err := unixhttp.DoDecode[proxiesResponse](ctx, socketPath, "/proxies", policy.RuntimeHTTPTimeout, policy.MaxAPIListBodyBytes, policy.MaxSocketErrorBytes)
	if err != nil {
		return nil, fmt.Errorf("list proxies: %w", err)
	}
	out := make([]ProxyInfo, 0, len(parsed.Proxies))
	for name, p := range parsed.Proxies {
		delay := 0
		if len(p.History) > 0 {
			delay = p.History[len(p.History)-1].Delay
		}
		out = append(out, ProxyInfo{
			Name:  name,
			Type:  p.Type,
			Now:   p.Now,
			All:   p.All,
			Delay: delay,
		})
	}
	slices.SortFunc(out, func(a, b ProxyInfo) int {
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

// SelectProxy switches the active node in a Mihomo selector group.
func SelectProxy(ctx context.Context, socketPath, group, node string) error {
	if strings.TrimSpace(group) == "" || strings.TrimSpace(node) == "" {
		return errors.New("group and node names are required")
	}
	payload, err := jsonutil.MarshalCompact(struct {
		Name string `json:"name"`
	}{Name: node})
	if err != nil {
		return err
	}
	_, err = doUnixRequest(ctx, socketPath, http.MethodPut, "/proxies/"+url.PathEscape(group), payload, policy.RuntimeHTTPTimeout, policy.MaxAPIActionBytes)
	if err != nil {
		return fmt.Errorf("select proxy %q in %q: %w", node, group, err)
	}
	return nil
}

// ResetProxySelection resets manual selection on a Mihomo group via DELETE /proxies/<group>.
func ResetProxySelection(ctx context.Context, socketPath, group string) error {
	if strings.TrimSpace(group) == "" {
		return errors.New("group name is required")
	}
	_, err := doUnixRequest(ctx, socketPath, http.MethodDelete, "/proxies/"+url.PathEscape(group), nil, policy.RuntimeHTTPTimeout, policy.MaxAPIActionBytes)
	if err != nil {
		return fmt.Errorf("reset group %q: %w", group, err)
	}
	return nil
}

func delayQuery(checkURL string, timeoutMS int) (string, time.Duration, error) {
	if checkURL == "" {
		checkURL = defaults.HealthCheckURL
	}
	if timeoutMS == 0 {
		timeoutMS = defaults.HealthCheckTimeout
	}
	if timeoutMS < 100 || timeoutMS > 60000 {
		return "", 0, fmt.Errorf("timeout %d ms out of range (100-60000)", timeoutMS)
	}
	q := url.Values{
		"url":     {checkURL},
		"timeout": {strconv.Itoa(timeoutMS)},
	}.Encode()
	return q, time.Duration(timeoutMS)*time.Millisecond + policy.DelayRequestGrace, nil
}

// MeasureProxyDelay probes a single Mihomo proxy or node and returns its latency in milliseconds.
func MeasureProxyDelay(ctx context.Context, socketPath, name, checkURL string, timeoutMS int) (int, error) {
	if strings.TrimSpace(name) == "" {
		return 0, errors.New("proxy name is required")
	}
	q, httpTimeout, err := delayQuery(checkURL, timeoutMS)
	if err != nil {
		return 0, err
	}
	path := "/proxies/" + url.PathEscape(name) + "/delay?" + q
	resp, err := unixhttp.DoDecode[delayResponse](ctx, socketPath, path, httpTimeout, policy.MaxAPIActionBytes, policy.MaxSocketErrorBytes)
	if err != nil {
		return 0, fmt.Errorf("measure proxy delay for %q: %w", name, err)
	}
	return resp.Delay, nil
}

// MeasureGroupDelay probes every node in a Mihomo group and returns node -> latency (ms).
func MeasureGroupDelay(ctx context.Context, socketPath, group, checkURL string, timeoutMS int) (map[string]int, error) {
	if strings.TrimSpace(group) == "" {
		return nil, errors.New("group name is required")
	}
	q, httpTimeout, err := delayQuery(checkURL, timeoutMS)
	if err != nil {
		return nil, err
	}
	path := "/group/" + url.PathEscape(group) + "/delay?" + q
	delays, err := unixhttp.DoDecode[map[string]int](ctx, socketPath, path, httpTimeout, policy.MaxAPIListBodyBytes, policy.MaxSocketErrorBytes)
	if err != nil {
		return nil, fmt.Errorf("measure group delay for %q: %w", group, err)
	}
	return delays, nil
}

// ConnectionCount returns the number of active Mihomo connections via GET /connections/count.
func ConnectionCount(ctx context.Context, socketPath string) (int, error) {
	resp, err := unixhttp.DoDecode[connectionCountResponse](ctx, socketPath, "/connections/count", policy.RuntimeHTTPTimeout, policy.MaxAPIActionBytes, policy.MaxSocketErrorBytes)
	if err != nil {
		return 0, fmt.Errorf("get connection count: %w", err)
	}
	return resp.Count, nil
}

// ListConnections returns active Mihomo connections and cumulative byte totals.
func ListConnections(ctx context.Context, socketPath string) (ConnectionSnapshot, error) {
	snap, err := unixhttp.DoDecode[ConnectionSnapshot](ctx, socketPath, "/connections", policy.RuntimeHTTPTimeout, policy.MaxAPIListBodyBytes, policy.MaxSocketErrorBytes)
	if err != nil {
		return ConnectionSnapshot{}, fmt.Errorf("list connections: %w", err)
	}
	return snap, nil
}

// CloseConnection closes a single active Mihomo connection by ID.
func CloseConnection(ctx context.Context, socketPath, id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("connection id is required")
	}
	_, err := doUnixRequest(ctx, socketPath, http.MethodDelete, "/connections/"+url.PathEscape(id), nil, policy.RuntimeHTTPTimeout, policy.MaxAPIActionBytes)
	if err != nil {
		return fmt.Errorf("close connection %q: %w", id, err)
	}
	return nil
}

// ReadMemory reads one frame from Mihomo's GET /memory stream and closes immediately.
func ReadMemory(ctx context.Context, socketPath string) (MemorySnapshot, error) {
	snap, err := readUnixFirstJSONLine[MemorySnapshot](ctx, socketPath, "/memory", policy.RuntimeHTTPTimeout)
	if err != nil {
		return MemorySnapshot{}, fmt.Errorf("read memory: %w", err)
	}
	return snap, nil
}

// ReadTraffic reads one frame from Mihomo's GET /traffic stream and closes immediately.
func ReadTraffic(ctx context.Context, socketPath string) (TrafficSnapshot, error) {
	snap, err := readUnixFirstJSONLine[TrafficSnapshot](ctx, socketPath, "/traffic", policy.RuntimeHTTPTimeout)
	if err != nil {
		return TrafficSnapshot{}, fmt.Errorf("read traffic: %w", err)
	}
	return snap, nil
}

type providerDetailResponse struct {
	Providers map[string]struct {
		VehicleType      string            `json:"vehicleType"`
		Behavior         string            `json:"behavior"`
		Format           string            `json:"format"`
		RuleCount        int               `json:"ruleCount"`
		UpdatedAt        string            `json:"updatedAt"`
		SubscriptionInfo *SubscriptionInfo `json:"subscriptionInfo"`
		Proxies          []struct{}        `json:"proxies"` // Only the count is used.
	} `json:"providers"`
}

// ListProviders returns non-Compatible proxy providers and all rule providers sorted by kind and name.
func ListProviders(ctx context.Context, socketPath string) ([]ProviderInfo, error) {
	var out []ProviderInfo
	for _, spec := range []struct {
		kind string
		path string
	}{
		{kind: "proxy", path: "/providers/proxies"},
		{kind: "rule", path: "/providers/rules"},
	} {
		parsed, err := unixhttp.DoDecode[providerDetailResponse](ctx, socketPath, spec.path, policy.RuntimeHTTPTimeout, policy.MaxAPIListBodyBytes, policy.MaxSocketErrorBytes)
		if err != nil {
			return nil, fmt.Errorf("list %s providers: %w", spec.kind, err)
		}
		for name, p := range parsed.Providers {
			if name == "" {
				continue
			}
			if spec.kind == "proxy" && strings.EqualFold(p.VehicleType, compatibleVehicleType) {
				continue
			}
			count := p.RuleCount
			if spec.kind == "proxy" {
				count = len(p.Proxies)
			}
			var sub *SubscriptionInfo
			if s := p.SubscriptionInfo; s != nil && (s.Upload > 0 || s.Download > 0 || s.Total > 0 || s.Expire > 0) {
				cp := *s
				sub = &cp
			}
			out = append(out, ProviderInfo{
				Kind:         spec.kind,
				Name:         name,
				VehicleType:  p.VehicleType,
				Behavior:     p.Behavior,
				Format:       p.Format,
				Count:        count,
				UpdatedAt:    p.UpdatedAt,
				Subscription: sub,
			})
		}
	}
	slices.SortFunc(out, func(a, b ProviderInfo) int {
		if c := strings.Compare(a.Kind, b.Kind); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

// UpdateProvider refreshes a single Mihomo proxy ("proxy") or rule ("rule") provider.
func UpdateProvider(ctx context.Context, socketPath, kind, name string) error {
	var prefix string
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "proxy":
		prefix = "/providers/proxies/"
	case "rule":
		prefix = "/providers/rules/"
	default:
		return fmt.Errorf("unsupported provider kind %q (expected proxy or rule)", kind)
	}
	if strings.TrimSpace(name) == "" {
		return errors.New("provider name is required")
	}
	_, err := doUnixRequest(ctx, socketPath, http.MethodPut, prefix+url.PathEscape(name), nil, policy.ProviderUpdateTimeout, policy.MaxAPIActionBytes)
	if err != nil {
		return fmt.Errorf("update %s provider %q: %w", kind, name, err)
	}
	return nil
}

type rulesResponse struct {
	Rules []struct {
		Index    *int   `json:"index"`
		Type     string `json:"type"`
		Payload  string `json:"payload"`
		Proxy    string `json:"proxy"`
		Disabled bool   `json:"disabled"`
		Extra    struct {
			Disabled bool `json:"disabled"`
		} `json:"extra"`
	} `json:"rules"`
}

// ListRules returns all active Mihomo rules with their snapshot indices.
func ListRules(ctx context.Context, socketPath string) ([]RuleInfo, error) {
	parsed, err := unixhttp.DoDecode[rulesResponse](ctx, socketPath, "/rules", policy.RuntimeHTTPTimeout, policy.MaxAPIListBodyBytes, policy.MaxSocketErrorBytes)
	if err != nil {
		return nil, fmt.Errorf("list rules: %w", err)
	}
	out := make([]RuleInfo, len(parsed.Rules))
	for i, r := range parsed.Rules {
		idx := i
		if r.Index != nil {
			idx = *r.Index
		}
		out[i] = RuleInfo{
			Index:    idx,
			Type:     r.Type,
			Payload:  r.Payload,
			Proxy:    r.Proxy,
			Disabled: r.Disabled || r.Extra.Disabled,
		}
	}
	return out, nil
}

// SetRuleDisabled enables or disables the Mihomo rule at snapshot index via PATCH /rules/disable.
func SetRuleDisabled(ctx context.Context, socketPath string, index int, disabled bool) error {
	if index < 0 {
		return fmt.Errorf("invalid rule index %d", index)
	}
	payload, err := jsonutil.MarshalCompact(map[string]bool{
		strconv.Itoa(index): disabled,
	})
	if err != nil {
		return err
	}
	_, err = doUnixRequest(ctx, socketPath, http.MethodPatch, "/rules/disable", payload, policy.RuntimeHTTPTimeout, policy.MaxAPIActionBytes)
	if err != nil {
		return fmt.Errorf("update rule %d state: %w", index, err)
	}
	return nil
}

// StreamLogs streams NDJSON records from Mihomo's GET /logs until ctx is canceled.
func StreamLogs(ctx context.Context, socketPath, level string, onEntry func(LogEntry)) error {
	if level != "" {
		switch strings.ToLower(level) {
		case "debug", "info", "warning", "error", "silent":
			level = strings.ToLower(level)
		default:
			return fmt.Errorf("unsupported log level %q (expected debug, info, warning, error, or silent)", level)
		}
	}
	path := "/logs"
	if level != "" {
		path += "?level=" + url.QueryEscape(level)
	}
	var buf bytes.Buffer
	return doUnixStream(ctx, socketPath, path, 0, func(reader *bufio.Reader) error {
		for {
			line, truncated, err := readBoundedStreamLine(reader, &buf, policy.MaxAPIStreamLineBytes)
			if !truncated && len(line) > 0 && onEntry != nil {
				trimmed := bytes.TrimSpace(line)
				if len(trimmed) > 0 {
					if entry, decErr := jsonutil.Decode[LogEntry](trimmed); decErr == nil {
						onEntry(entry)
					}
				}
			}
			if err != nil {
				if errors.Is(err, io.EOF) || errors.Is(ctx.Err(), context.Canceled) {
					return nil
				}
				return err
			}
		}
	})
}

func readBoundedStreamLine(reader *bufio.Reader, buf *bytes.Buffer, maxBytes int) ([]byte, bool, error) {
	buf.Reset()
	truncated := false
	for {
		frag, err := reader.ReadSlice('\n')
		if !truncated {
			if buf.Len()+len(frag) > maxBytes {
				truncated = true
				buf.Reset()
			} else if buf.Len() > 0 || errors.Is(err, bufio.ErrBufferFull) {
				buf.Write(frag)
			} else {
				return frag, false, err
			}
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			if truncated {
				return nil, true, err
			}
			return buf.Bytes(), false, err
		}
	}
}

func readUnixFirstJSONLine[T any](ctx context.Context, socketPath, path string, timeout time.Duration) (T, error) {
	var zero T
	var out T
	var buf bytes.Buffer
	err := doUnixStream(ctx, socketPath, path, timeout, func(reader *bufio.Reader) error {
		line, truncated, readErr := readBoundedStreamLine(reader, &buf, policy.MaxAPIStreamLineBytes)
		if truncated {
			return fmt.Errorf("stream response exceeds %d bytes", policy.MaxAPIStreamLineBytes)
		}
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			if readErr != nil {
				return readErr
			}
			return errors.New("empty stream response")
		}
		decoded, decErr := jsonutil.Decode[T](trimmed)
		if decErr != nil {
			return decErr
		}
		out = decoded
		return nil
	})
	if err != nil {
		return zero, err
	}
	return out, nil
}

func doUnixStream(ctx context.Context, socketPath, path string, timeout time.Duration, fn func(*bufio.Reader) error) error {
	if socketPath == "" {
		return errors.New("mihomo unix socket path is empty")
	}
	return unixhttp.Stream(ctx, socketPath, path, timeout, policy.MaxSocketErrorBytes, fn)
}
