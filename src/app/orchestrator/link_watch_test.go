package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	nl "github.com/vishvananda/netlink"

	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

func TestCollectWatchedInterfaces(t *testing.T) {
	raw := `
config main 'settings'
    option tproxy_input_interfaces 'br-lan br-guest'
    list nft_excluded_hijack_dns_interfaces 'br-guest'
    list nft_excluded_hijack_dns_interfaces 'br-iot'

config proxy 'proxy'
    option controller_bind_interface '-'
    option interface_name 'eth0'

config proxies
    option enabled '1'
    option mode 'uri'
    option interface_name 'wg0'

config proxies
    option enabled '0'
    option mode 'uri'
    option interface_name 'ignored-disabled'

config proxies
    option enabled '1'
    option mode 'object'
    option proxy_link_object '{"type":"direct","interface-name":"warpYB"}'

config proxy_provider
    option enabled '1'
    option override_interface_name 'wg1'

config proxy_provider
    option enabled '0'
    option override_interface_name 'ignored-provider'
`
	cfg, err := uci.ParseString(raw)
	if err != nil {
		t.Fatal(err)
	}
	got := collectWatchedInterfaces(cfg)
	want := []string{"br-guest", "br-iot", "br-lan", "eth0", "warpYB", "wg0", "wg1"}
	if !slices.Equal(got, want) {
		t.Fatalf("unexpected watched interfaces: got %v, want %v", got, want)
	}
}

func TestInterfaceLinkWatcherTransitions(t *testing.T) {
	state := map[string]linkState{
		"br-lan": linkStateUp,
		"warpYB": linkStateDown,
	}
	var logs []string
	var events []Event
	w := newInterfaceLinkWatcher([]string{"br-lan", "warpYB"}, func(warn bool, format string, args ...any) {
		level := "INFO"
		if warn {
			level = "WARN"
		}
		logs = append(logs, level+": "+fmt.Sprintf(format, args...))
	}, func(ev Event) {
		events = append(events, ev)
	})
	w.probeFn = func(name string) linkState {
		st, ok := state[name]
		if !ok {
			return linkStateMissing
		}
		return st
	}

	w.initStates()
	wantInit := []string{"WARN: Interface warpYB is down"}
	if !slices.Equal(logs, wantInit) {
		t.Fatalf("unexpected init logs: got %v, want %v", logs, wantInit)
	}
	if len(events) != 1 || events[0].Type != eventInterfaceDown || events[0].Reason != "" || !slices.Equal(events[0].Resources, []string{"warpYB"}) {
		t.Fatalf("unexpected init events: %+v", events)
	}

	// No change -> no duplicate log or event.
	w.checkNow(t.Context())
	if len(logs) != 1 || len(events) != 1 {
		t.Fatalf("expected no duplicate logs/events when unchanged, got logs=%v events=%+v", logs, events)
	}

	// Down -> up and up -> missing transitions.
	logs = nil
	events = nil
	state["warpYB"] = linkStateUp
	delete(state, "br-lan")
	w.checkNow(t.Context())
	wantTransitions := []string{
		"WARN: Interface br-lan state changed (up -> missing)",
		"INFO: Interface warpYB state changed (down -> up)",
	}
	if !slices.Equal(logs, wantTransitions) {
		t.Fatalf("unexpected transition logs: got %v, want %v", logs, wantTransitions)
	}
	if len(events) != 2 ||
		events[0].Type != eventInterfaceMissing || events[0].Reason != "up" || !slices.Equal(events[0].Resources, []string{"br-lan"}) ||
		events[1].Type != eventInterfaceUp || events[1].Reason != "down" || !slices.Equal(events[1].Resources, []string{"warpYB"}) {
		t.Fatalf("unexpected transition events: %+v", events)
	}

	// Reload adds a new missing interface and drops br-lan.
	logs = nil
	events = nil
	if !w.SetInterfaces([]string{"warpYB", "wg0"}) {
		t.Fatal("expected SetInterfaces to report change")
	}
	if !slices.Equal(logs, []string{"WARN: Interface wg0 is missing"}) {
		t.Fatalf("unexpected reload logs: %v", logs)
	}
	if len(events) != 1 || events[0].Type != eventInterfaceMissing || events[0].Reason != "" || !slices.Equal(events[0].Resources, []string{"wg0"}) {
		t.Fatalf("unexpected reload events: %+v", events)
	}
	if w.SetInterfaces([]string{"wg0", "warpYB"}) {
		t.Fatal("expected unchanged SetInterfaces to return false")
	}
	w.Close()
}

func TestInterfaceLinkWatcherResubscribesAndChecksNow(t *testing.T) {
	var mu sync.Mutex
	curState := linkStateDown
	var logs []string
	var events []Event
	resubscribed := make(chan struct{})
	var calls int

	w := newInterfaceLinkWatcher([]string{"wg0"}, func(warn bool, format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		level := "INFO"
		if warn {
			level = "WARN"
		}
		logs = append(logs, level+": "+fmt.Sprintf(format, args...))
	}, func(ev Event) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	})
	w.retryBackoffs = []time.Duration{time.Millisecond}
	w.probeFn = func(string) linkState {
		mu.Lock()
		defer mu.Unlock()
		return curState
	}
	w.subscribeFn = func(ch chan<- nl.LinkUpdate, _ <-chan struct{}, onErr func(error)) error {
		mu.Lock()
		calls++
		call := calls
		mu.Unlock()
		if call == 1 {
			return errors.New("temporary subscribe failure")
		}
		if call == 2 {
			mu.Lock()
			curState = linkStateUp
			mu.Unlock()
			onErr(errors.New("ENOBUFS"))
			close(ch)
			return nil
		}
		close(resubscribed)
		return nil
	}
	w.initStates()

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- w.Run(ctx)
	}()

	select {
	case <-resubscribed:
	case <-time.After(time.Second):
		cancel()
		t.Fatal("timed out waiting for link watcher resubscribe")
	}

	deadline := time.Now().Add(time.Second)
	for {
		mu.Lock()
		hasUp := slices.ContainsFunc(events, func(ev Event) bool { return ev.Type == eventInterfaceUp })
		mu.Unlock()
		if hasUp {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("timed out waiting for checkNow event after resubscribe")
		}
		time.Sleep(time.Millisecond)
	}

	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	joined := strings.Join(logs, "\n")
	if !strings.Contains(joined, "temporary subscribe failure") || !strings.Contains(joined, "ENOBUFS") {
		t.Fatalf("expected subscribe and netlink errors logged, got:\n%s", joined)
	}
}
