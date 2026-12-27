package core

import (
	"context"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func startFakeMihomoSocket(t *testing.T, handler http.Handler) string {
	t.Helper()
	sockPath := filepath.Join(t.TempDir(), "mihomo.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix socket: %v", err)
	}
	srv := &http.Server{Handler: handler}
	go func() {
		_ = srv.Serve(ln)
	}()
	t.Cleanup(func() {
		_ = srv.Close()
		_ = ln.Close()
	})
	return sockPath
}

func TestRuntimeActions(t *testing.T) {
	var (
		mu   sync.Mutex
		hits []string
	)
	record := func(r *http.Request) {
		mu.Lock()
		hits = append(hits, r.Method+" "+r.URL.EscapedPath())
		mu.Unlock()
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /cache/dns/flush", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /cache/fakeip/flush", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("DELETE /connections", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /providers/proxies", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"providers":{"GLOBAL":{"vehicleType":"Compatible"},"sub one":{"vehicleType":"HTTP"}}}`))
	})
	mux.HandleFunc("PUT /providers/proxies/", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /providers/rules", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"providers":{"ok_rule":{},"bad_rule":{}}}`))
	})
	mux.HandleFunc("PUT /providers/rules/ok_rule", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("PUT /providers/rules/bad_rule", func(w http.ResponseWriter, r *http.Request) {
		record(r)
		http.Error(w, "upstream timeout", http.StatusBadGateway)
	})

	sock := startFakeMihomoSocket(t, mux)
	ctx := context.Background()

	if err := FlushDNSCache(ctx, sock); err != nil {
		t.Fatalf("FlushDNSCache failed: %v", err)
	}
	if err := FlushFakeIPCache(ctx, sock); err != nil {
		t.Fatalf("FlushFakeIPCache failed: %v", err)
	}
	if err := CloseAllConnections(ctx, sock); err != nil {
		t.Fatalf("CloseAllConnections failed: %v", err)
	}

	results, err := UpdateProviders(ctx, sock)
	if err == nil || !strings.Contains(err.Error(), "1 provider update(s) failed") {
		t.Fatalf("UpdateProviders err = %v, want partial failure", err)
	}
	if len(results) != 3 {
		t.Fatalf("UpdateProviders results = %+v, want 3 entries", results)
	}
	if results[0].Kind != "proxy" || results[0].Name != "sub one" || results[0].Err != nil {
		t.Errorf("unexpected proxy provider result: %+v", results[0])
	}
	if results[1].Kind != "rule" || results[1].Name != "bad_rule" || results[1].Err == nil {
		t.Errorf("unexpected bad_rule result: %+v", results[1])
	}
	if results[2].Kind != "rule" || results[2].Name != "ok_rule" || results[2].Err != nil {
		t.Errorf("unexpected ok_rule result: %+v", results[2])
	}

	wantHits := []string{
		"POST /cache/dns/flush",
		"POST /cache/fakeip/flush",
		"DELETE /connections",
		"GET /providers/proxies",
		"PUT /providers/proxies/sub%20one",
		"GET /providers/rules",
		"PUT /providers/rules/bad_rule",
		"PUT /providers/rules/ok_rule",
	}
	if !slices.Equal(hits, wantHits) {
		t.Fatalf("hits = %v, want %v", hits, wantHits)
	}
}

func TestListProvidersCountsProxyObjects(t *testing.T) {
	sock := startFakeMihomoSocket(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/providers/proxies" {
			io.WriteString(w, `{"providers":{"sample":{"proxies":[{},{"name":"same"},{"name":"same","nested":[1,2]}]}}}`)
			return
		}
		io.WriteString(w, `{"providers":{}}`)
	}))
	providers, err := ListProviders(t.Context(), sock)
	if err != nil || len(providers) != 1 || providers[0].Count != 3 {
		t.Fatalf("expected all three proxy objects to be counted, err=%v", err)
	}
}

func TestRuntimeExtendedAPI(t *testing.T) {
	var (
		mu          sync.Mutex
		selectBody  string
		disableBody string
		closedID    string
		delayQuery  string
		updatedPath string
	)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /proxies", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"proxies":{"GLOBAL":{"type":"Selector","now":"eu1","all":["eu1"],"history":[{"delay":42}]}}}`))
	})
	mux.HandleFunc("PUT /proxies/GLOBAL", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		selectBody = string(b)
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("DELETE /proxies/GLOBAL", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /proxies/eu1/delay", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		delayQuery = r.URL.RawQuery
		mu.Unlock()
		_, _ = w.Write([]byte(`{"delay":37}`))
	})
	mux.HandleFunc("GET /group/GLOBAL/delay", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"eu1":37,"us1":120}`))
	})
	mux.HandleFunc("GET /connections/count", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"count":5}`))
	})
	mux.HandleFunc("GET /connections", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"uploadTotal":100,"downloadTotal":200,"connections":[{"id":"c1","upload":10,"download":20,"rule":"MATCH","chains":["eu1"],"metadata":{"network":"tcp","sourceIP":"192.168.1.2","sourcePort":"12345","destinationIP":"1.1.1.1","destinationPort":"443"}}]}`))
	})
	mux.HandleFunc("DELETE /connections/", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		closedID = r.URL.EscapedPath()
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /version", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"meta":true,"version":"v1.19.34"}`))
	})
	mux.HandleFunc("GET /memory", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{\"inuse\":2048,\"oslimit\":4096}\n"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	})
	mux.HandleFunc("GET /traffic", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{\"up\":512,\"down\":1024}\n"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	})
	mux.HandleFunc("GET /providers/proxies", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"providers":{"GLOBAL":{"vehicleType":"Compatible"},"sub1":{"vehicleType":"HTTP","proxies":[{"name":"eu1"},{"name":"eu2"}],"updatedAt":"2026-12-20T12:00:00Z","subscriptionInfo":{"Upload":100,"Download":200,"Total":1024,"Expire":1798675200}}}}`))
	})
	mux.HandleFunc("GET /providers/rules", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"providers":{"r1":{"vehicleType":"HTTP","behavior":"domain","format":"mrs","ruleCount":99,"updatedAt":"2026-12-20T12:00:00Z"}}}`))
	})
	mux.HandleFunc("PUT /providers/rules/r1", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		updatedPath = r.URL.EscapedPath()
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /rules", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"rules":[{"index":0,"type":"DomainSuffix","payload":"example.com","proxy":"eu1","extra":{"disabled":false}},{"index":1,"type":"Match","payload":"","proxy":"DIRECT","extra":{"disabled":true}}]}`))
	})
	mux.HandleFunc("PATCH /rules/disable", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		disableBody = string(b)
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /logs", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{\"type\":\"info\",\"payload\":\"hello\"}\n{\"type\":\"warning\",\"payload\":\"warn\"}\n"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-r.Context().Done()
	})

	sock := startFakeMihomoSocket(t, mux)
	ctx := context.Background()

	proxies, err := ListProxies(ctx, sock)
	if err != nil || len(proxies) != 1 || proxies[0].Delay != 42 || proxies[0].Now != "eu1" {
		t.Fatalf("ListProxies = (%+v, %v)", proxies, err)
	}
	if err := SelectProxy(ctx, sock, "GLOBAL", "eu1"); err != nil || selectBody != `{"name":"eu1"}` {
		t.Fatalf("SelectProxy body=%q err=%v", selectBody, err)
	}
	if err := ResetProxySelection(ctx, sock, "GLOBAL"); err != nil {
		t.Fatalf("ResetProxySelection failed: %v", err)
	}
	if ms, err := MeasureProxyDelay(ctx, sock, "eu1", "https://example.com/204", 3000); err != nil || ms != 37 || !strings.Contains(delayQuery, "timeout=3000") {
		t.Fatalf("MeasureProxyDelay = (%d, %v, query=%q)", ms, err, delayQuery)
	}
	if delays, err := MeasureGroupDelay(ctx, sock, "GLOBAL", "", 0); err != nil || delays["us1"] != 120 {
		t.Fatalf("MeasureGroupDelay = (%+v, %v)", delays, err)
	}

	if cnt, err := ConnectionCount(ctx, sock); err != nil || cnt != 5 {
		t.Fatalf("ConnectionCount = (%d, %v)", cnt, err)
	}
	conns, err := ListConnections(ctx, sock)
	if err != nil || len(conns.Connections) != 1 || conns.Connections[0].ID != "c1" {
		t.Fatalf("ListConnections = (%+v, %v)", conns, err)
	}
	if err := CloseConnection(ctx, sock, "c1"); err != nil || closedID != "/connections/c1" {
		t.Fatalf("CloseConnection path=%q err=%v", closedID, err)
	}

	if err := CheckHealth(ctx, sock, time.Second); err != nil {
		t.Fatalf("CheckHealth failed: %v", err)
	}
	mem, err := ReadMemory(ctx, sock)
	if err != nil || mem.InUse != 2048 || mem.OSLimit != 4096 {
		t.Fatalf("ReadMemory = (%+v, %v)", mem, err)
	}
	traf, err := ReadTraffic(ctx, sock)
	if err != nil || traf.Up != 512 || traf.Down != 1024 {
		t.Fatalf("ReadTraffic = (%+v, %v)", traf, err)
	}

	provs, err := ListProviders(ctx, sock)
	if err != nil || len(provs) != 2 || provs[0].Count != 2 || provs[1].Count != 99 {
		t.Fatalf("ListProviders = (%+v, %v)", provs, err)
	}
	if provs[0].Subscription == nil || provs[0].Subscription.Upload != 100 || provs[0].Subscription.Download != 200 || provs[0].Subscription.Total != 1024 || provs[0].Subscription.Expire != 1798675200 {
		t.Fatalf("unexpected proxy subscriptionInfo: %+v", provs[0].Subscription)
	}
	if provs[1].Subscription != nil {
		t.Fatalf("expected nil subscriptionInfo for rule provider, got: %+v", provs[1].Subscription)
	}
	if err := UpdateProvider(ctx, sock, "rule", "r1"); err != nil || updatedPath != "/providers/rules/r1" {
		t.Fatalf("UpdateProvider path=%q err=%v", updatedPath, err)
	}

	rules, err := ListRules(ctx, sock)
	if err != nil || len(rules) != 2 || rules[1].Index != 1 || !rules[1].Disabled {
		t.Fatalf("ListRules = (%+v, %v)", rules, err)
	}
	if err := SetRuleDisabled(ctx, sock, 2, true); err != nil || disableBody != `{"2":true}` {
		t.Fatalf("SetRuleDisabled body=%q err=%v", disableBody, err)
	}

	logCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var entries []LogEntry
	err = StreamLogs(logCtx, sock, "info", func(e LogEntry) {
		entries = append(entries, e)
		if len(entries) == 2 {
			cancel()
		}
	})
	if err != nil || len(entries) != 2 || entries[0].Payload != "hello" || entries[1].Type != "warning" {
		t.Fatalf("StreamLogs = (%+v, %v)", entries, err)
	}
}

func TestStreamLogsSkipsOversizedLine(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "mihomo.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"type":"info","payload":"before"}` + "\n"))
			_, _ = w.Write([]byte(`{"type":"info","payload":"` + strings.Repeat("x", (64<<10)+4096) + `"}` + "\n"))
			_, _ = w.Write([]byte(`{"type":"error","payload":"after"}` + "\n"))
		}),
	}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	var entries []LogEntry
	if err := StreamLogs(context.Background(), sock, "info", func(e LogEntry) {
		entries = append(entries, e)
	}); err != nil {
		t.Fatalf("StreamLogs failed on oversized line: %v", err)
	}
	if len(entries) != 2 || entries[0].Payload != "before" || entries[1].Type != "error" || entries[1].Payload != "after" {
		t.Fatalf("StreamLogs entries = %+v, want [before, after]", entries)
	}
}
