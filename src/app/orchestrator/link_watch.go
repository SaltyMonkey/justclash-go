package orchestrator

import (
	"context"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	nl "github.com/vishvananda/netlink"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

const linkWatchDebounce = 1500 * time.Millisecond

type linkState uint8

const (
	linkStateMissing linkState = iota
	linkStateDown
	linkStateUp
)

func (s linkState) String() string {
	switch s {
	case linkStateUp:
		return "up"
	case linkStateDown:
		return "down"
	default:
		return "missing"
	}
}

func (s linkState) eventType() EventType {
	switch s {
	case linkStateUp:
		return eventInterfaceUp
	case linkStateDown:
		return eventInterfaceDown
	default:
		return eventInterfaceMissing
	}
}

type interfaceLinkWatcher struct {
	debounce      time.Duration
	retryBackoffs []time.Duration
	probeFn       func(iface string) linkState
	subscribeFn   func(ch chan<- nl.LinkUpdate, done <-chan struct{}, onErr func(error)) error
	onLog         func(warn bool, format string, args ...any)
	onEvent       func(event Event)

	mu     sync.Mutex
	states map[string]linkState
	timer  *time.Timer
	closed bool
}

func collectWatchedInterfaces(cfg *uci.Config) []string {
	if cfg == nil {
		return nil
	}
	seen := make(map[string]struct{})
	add := func(raw string) {
		name := strings.TrimSpace(raw)
		if name == "" || name == defaults.BindUnspecified {
			return
		}
		seen[name] = struct{}{}
	}

	if settingsSec, ok := cfg.Section("settings"); ok {
		for _, name := range settingsSec.GetListOrFields("tproxy_input_interfaces") {
			add(name)
		}
		for _, name := range settingsSec.GetListOrFields("nft_excluded_hijack_dns_interfaces") {
			add(name)
		}
	}
	if proxySec, ok := cfg.Section("proxy"); ok {
		add(proxySec.GetOr("controller_bind_interface", ""))
		add(proxySec.GetOr("interface_name", ""))
	}
	for _, sec := range cfg.SectionsByType("proxies") {
		if !(&sec).GetBoolOr("enabled", true) {
			continue
		}
		if (&sec).GetTrimmedOr("mode", "uri") == "object" {
			add(extractProxyObjectInterfaceName(sec.GetOr("proxy_link_object", "")))
			continue
		}
		add(sec.GetOr("interface_name", ""))
	}
	for _, sec := range cfg.SectionsByType("proxy_provider") {
		if !(&sec).GetBoolOr("enabled", true) {
			continue
		}
		add(sec.GetOr("override_interface_name", ""))
	}

	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

func extractProxyObjectInterfaceName(rawObj string) string {
	rawObj = strings.TrimSpace(rawObj)
	if rawObj == "" {
		return ""
	}
	obj, err := jsonutil.Decode[struct {
		InterfaceName string `json:"interface-name"`
	}]([]byte(rawObj))
	if err != nil {
		return ""
	}
	return obj.InterfaceName
}

func probeLinkState(name string) linkState {
	info, err := net.InterfaceByName(name)
	if err != nil || info == nil {
		return linkStateMissing
	}
	if info.Flags&net.FlagUp != 0 {
		return linkStateUp
	}
	return linkStateDown
}

func newInterfaceLinkWatcher(ifaces []string, onLog func(warn bool, format string, args ...any), onEvent func(event Event)) *interfaceLinkWatcher {
	states := make(map[string]linkState, len(ifaces))
	for _, name := range ifaces {
		states[name] = linkStateUp
	}
	return &interfaceLinkWatcher{
		debounce: linkWatchDebounce,
		probeFn:  probeLinkState,
		onLog:    onLog,
		onEvent:  onEvent,
		states:   states,
	}
}

func (w *interfaceLinkWatcher) initStates() {
	w.mu.Lock()
	names := sortedStateKeys(w.states)
	probe := w.probeFn
	logFn := w.onLog
	eventFn := w.onEvent
	w.mu.Unlock()

	if probe == nil {
		return
	}
	for _, name := range names {
		st := probe(name)
		w.mu.Lock()
		if _, ok := w.states[name]; ok {
			w.states[name] = st
		}
		w.mu.Unlock()
		if st != linkStateUp {
			if logFn != nil {
				logFn(true, "Interface %s is %s", name, st)
			}
			if eventFn != nil {
				eventFn(Event{Type: st.eventType(), Resources: []string{name}})
			}
		}
	}
}

func (w *interfaceLinkWatcher) SetInterfaces(ifaces []string) bool {
	nextSet := make(map[string]struct{}, len(ifaces))
	for _, name := range ifaces {
		nextSet[name] = struct{}{}
	}

	w.mu.Lock()
	changed := len(nextSet) != len(w.states)
	if !changed {
		for name := range nextSet {
			if _, ok := w.states[name]; !ok {
				changed = true
				break
			}
		}
	}
	var added []string
	for name := range w.states {
		if _, keep := nextSet[name]; !keep {
			delete(w.states, name)
		}
	}
	for _, name := range ifaces {
		if _, exists := w.states[name]; !exists {
			w.states[name] = linkStateUp
			added = append(added, name)
		}
	}
	probe := w.probeFn
	logFn := w.onLog
	eventFn := w.onEvent
	w.mu.Unlock()

	if probe != nil {
		for _, name := range added {
			st := probe(name)
			w.mu.Lock()
			if _, ok := w.states[name]; ok {
				w.states[name] = st
			}
			w.mu.Unlock()
			if st != linkStateUp {
				if logFn != nil {
					logFn(true, "Interface %s is %s", name, st)
				}
				if eventFn != nil {
					eventFn(Event{Type: st.eventType(), Resources: []string{name}})
				}
			}
		}
	}
	return changed
}

func (w *interfaceLinkWatcher) watchesName(name string) bool {
	if name == "" {
		return true
	}
	w.mu.Lock()
	_, ok := w.states[name]
	w.mu.Unlock()
	return ok
}

func (w *interfaceLinkWatcher) Close() {
	w.mu.Lock()
	w.closed = true
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.mu.Unlock()
}

func (w *interfaceLinkWatcher) Run(ctx context.Context) error {
	defer w.Close()

	subscribe := w.subscribeFn
	if subscribe == nil {
		subscribe = func(ch chan<- nl.LinkUpdate, done <-chan struct{}, onErr func(error)) error {
			return nl.LinkSubscribeWithOptions(ch, done, nl.LinkSubscribeOptions{ErrorCallback: onErr})
		}
	}
	return netlinkLoop[nl.LinkUpdate]{
		label:     "Interface link watcher",
		backoffs:  w.retryBackoffs,
		subscribe: subscribe,
		onEvent: func(upd nl.LinkUpdate) {
			if attrs := upd.Attrs(); attrs != nil && w.watchesName(attrs.Name) {
				w.scheduleCheck(ctx)
			}
		},
		onResubscribe: func() { w.checkNow(ctx) },
		onLog:         w.onLog,
	}.run(ctx)
}

func (w *interfaceLinkWatcher) scheduleCheck(ctx context.Context) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || ctx.Err() != nil {
		return
	}
	if w.timer != nil {
		w.timer.Stop()
	}
	w.timer = time.AfterFunc(w.debounce, func() {
		w.checkNow(ctx)
	})
}

func (w *interfaceLinkWatcher) checkNow(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	names := sortedStateKeys(w.states)
	probe := w.probeFn
	logFn := w.onLog
	eventFn := w.onEvent
	w.mu.Unlock()

	if probe == nil {
		return
	}
	type transition struct {
		name string
		prev linkState
		next linkState
	}
	var transitions []transition
	for _, name := range names {
		next := probe(name)
		w.mu.Lock()
		prev, ok := w.states[name]
		if ok && prev != next {
			w.states[name] = next
			transitions = append(transitions, transition{name: name, prev: prev, next: next})
		}
		w.mu.Unlock()
	}
	if logFn == nil && eventFn == nil {
		return
	}
	for _, tr := range transitions {
		if logFn != nil {
			logFn(tr.next != linkStateUp, "Interface %s state changed (%s -> %s)", tr.name, tr.prev, tr.next)
		}
		if eventFn != nil {
			eventFn(Event{Type: tr.next.eventType(), Reason: tr.prev.String(), Resources: []string{tr.name}})
		}
	}
}

func sortedStateKeys(m map[string]linkState) []string {
	out := make([]string, 0, len(m))
	for name := range m {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}
