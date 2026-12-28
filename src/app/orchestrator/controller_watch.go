package orchestrator

import (
	"context"
	"net"
	"sync"
	"time"

	nl "github.com/vishvananda/netlink"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
)

const controllerIPDebounce = 2 * time.Second

type controllerIPWatcher struct {
	debounce      time.Duration
	retryBackoffs []time.Duration
	resolveFn     func(iface string) (string, error)
	lookupIndexFn func(iface string) int
	subscribeFn   func(ch chan<- nl.AddrUpdate, done <-chan struct{}, onErr func(error)) error
	onChange      func(iface, oldIP, newIP string)
	onLog         func(warn bool, format string, args ...any)

	mu        sync.Mutex
	iface     string
	linkIndex int
	currentIP string
	timer     *time.Timer
	closed    bool
}

func lookupLinkIndex(iface string) int {
	if iface == "" || iface == defaults.BindUnspecified {
		return 0
	}
	info, err := net.InterfaceByName(iface)
	if err != nil || info == nil {
		return 0
	}
	return info.Index
}

func newControllerIPWatcher(iface, currentIP string, onChange func(iface, oldIP, newIP string)) *controllerIPWatcher {
	return &controllerIPWatcher{
		debounce:      controllerIPDebounce,
		resolveFn:     ResolveControllerBindAddr,
		lookupIndexFn: lookupLinkIndex,
		onChange:      onChange,
		iface:         iface,
		linkIndex:     lookupLinkIndex(iface),
		currentIP:     currentIP,
	}
}

func (w *controllerIPWatcher) SetTarget(iface, currentIP string) (ifaceChanged bool) {
	w.mu.Lock()
	ifaceChanged = w.iface != iface
	needIndex := ifaceChanged || w.linkIndex == 0
	lookup := w.lookupIndexFn
	w.iface = iface
	w.currentIP = currentIP
	if ifaceChanged {
		w.linkIndex = 0
	}
	w.mu.Unlock()

	if needIndex && lookup != nil {
		if idx := lookup(iface); idx != 0 {
			w.mu.Lock()
			if w.iface == iface {
				w.linkIndex = idx
			}
			w.mu.Unlock()
		}
	}
	return ifaceChanged
}

func (w *controllerIPWatcher) matchesLinkIndex(linkIndex int) bool {
	w.mu.Lock()
	targetIdx := w.linkIndex
	w.mu.Unlock()
	return targetIdx == 0 || linkIndex == 0 || linkIndex == targetIdx
}

func (w *controllerIPWatcher) Close() {
	w.mu.Lock()
	w.closed = true
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.mu.Unlock()
}

func (w *controllerIPWatcher) Run(ctx context.Context) error {
	defer w.Close()

	subscribe := w.subscribeFn
	if subscribe == nil {
		subscribe = func(ch chan<- nl.AddrUpdate, done <-chan struct{}, onErr func(error)) error {
			return nl.AddrSubscribeWithOptions(ch, done, nl.AddrSubscribeOptions{ErrorCallback: onErr})
		}
	}
	return netlinkLoop[nl.AddrUpdate]{
		label:     "Controller IP watcher",
		backoffs:  w.retryBackoffs,
		subscribe: subscribe,
		onEvent: func(upd nl.AddrUpdate) {
			if w.matchesLinkIndex(upd.LinkIndex) {
				w.scheduleCheck(ctx)
			}
		},
		onResubscribe: func() { w.checkNow(ctx) },
		onLog:         w.onLog,
	}.run(ctx)
}

func (w *controllerIPWatcher) scheduleCheck(ctx context.Context) {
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

func (w *controllerIPWatcher) checkNow(ctx context.Context) {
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
	iface := w.iface
	oldIP := w.currentIP
	linkIndex := w.linkIndex
	resolveFn := w.resolveFn
	lookup := w.lookupIndexFn
	onChange := w.onChange
	w.mu.Unlock()

	if iface == "" || iface == defaults.BindUnspecified || resolveFn == nil {
		return
	}
	newIP, err := resolveFn(iface)
	if err != nil {
		return
	}
	if linkIndex == 0 && lookup != nil {
		if idx := lookup(iface); idx != 0 {
			w.mu.Lock()
			if w.iface == iface {
				w.linkIndex = idx
			}
			w.mu.Unlock()
		}
	}
	if newIP == "" || newIP == oldIP {
		return
	}
	if onChange != nil {
		onChange(iface, oldIP, newIP)
	}
}
