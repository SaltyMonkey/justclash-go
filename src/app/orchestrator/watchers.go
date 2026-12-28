package orchestrator

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
)

type netlinkLoop[T any] struct {
	label         string
	backoffs      []time.Duration
	subscribe     func(ch chan<- T, done <-chan struct{}, onErr func(error)) error
	onEvent       func(T)
	onResubscribe func()
	onLog         func(warn bool, format string, args ...any)
}

func (l netlinkLoop[T]) run(ctx context.Context) error {
	backoffs := l.backoffs
	if len(backoffs) == 0 {
		backoffs = policy.NetlinkWatcherRetryBackoffs()
	}
	attempt := 0
	needSync := false

	for ctx.Err() == nil {
		startedAt, err := l.watchOnce(ctx, needSync)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil && time.Since(startedAt) >= policy.CoreHealthyThreshold {
			attempt = 0
		}
		delay := backoffs[min(attempt, len(backoffs)-1)]
		attempt++
		needSync = true

		if err != nil {
			l.warnf("%s netlink subscribe failed (%v); retrying in %s", l.label, err, delay)
		} else {
			l.warnf("%s netlink subscription closed; resubscribing in %s", l.label, delay)
		}
		if !sleepCtx(ctx, delay) {
			return ctx.Err()
		}
	}
	return ctx.Err()
}

func (l netlinkLoop[T]) watchOnce(ctx context.Context, needSync bool) (time.Time, error) {
	ch := make(chan T, 16)
	done := make(chan struct{})
	defer close(done)

	onErr := func(err error) {
		if ctx.Err() == nil {
			l.warnf("%s netlink error: %v", l.label, err)
		}
	}
	if err := l.subscribe(ch, done, onErr); err != nil {
		return time.Time{}, err
	}
	startedAt := time.Now()
	if needSync && l.onResubscribe != nil {
		l.onResubscribe()
	}
	for {
		select {
		case <-ctx.Done():
			return startedAt, ctx.Err()
		case upd, ok := <-ch:
			if !ok {
				return startedAt, nil
			}
			l.onEvent(upd)
		}
	}
}

func (l netlinkLoop[T]) warnf(format string, args ...any) {
	if l.onLog != nil {
		l.onLog(true, format, args...)
	}
}

func sleepCtx(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (o *Orchestrator) reconcileControllerWatcherLocked(ctx context.Context, bindInterface, bindAddr string) error {
	if bindInterface == "" || bindInterface == defaults.BindUnspecified {
		o.stopControllerWatcherLocked()
		return nil
	}
	if o.ctrlWatcher == nil {
		wCtx, cancel := context.WithCancel(ctx)
		cw := newControllerIPWatcher(bindInterface, bindAddr, func(iface, oldIP, newIP string) {
			o.handleControllerIPChange(ctx, iface, oldIP, newIP)
		})
		cw.onLog = func(warn bool, format string, args ...any) {
			if warn {
				o.log.Warnf(format, args...)
			} else {
				o.log.Infof(format, args...)
			}
		}
		o.ctrlWatcher = cw
		o.ctrlWatchCancel = cancel
		go func() {
			if err := cw.Run(wCtx); err != nil && !errors.Is(err, context.Canceled) {
				o.log.Warnf("Controller IP watcher stopped: %v", err)
			}
		}()
		o.log.Infof("Controller IP watcher installed: %s (%s)", bindInterface, bindAddr)
		return nil
	}
	if o.ctrlWatcher.SetTarget(bindInterface, bindAddr) {
		o.log.Infof("Updated controller IP watcher: %s (%s)", bindInterface, bindAddr)
	}
	return nil
}

func (o *Orchestrator) handleControllerIPChange(ctx context.Context, iface, oldIP, newIP string) {
	if o.stopRequested.Load() || o.statusSnapshot().State != "running" {
		return
	}
	o.log.Infof("Controller interface %s IP changed (%s -> %s); reloading", iface, oldIP, newIP)
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.stopRequested.Load() {
		return
	}
	if err := o.reloadLocked(ctx); err != nil {
		o.log.Errorf("Controller IP reload failed: %v", err)
	}
}

func (o *Orchestrator) stopControllerWatcherLocked() {
	if o.ctrlWatchCancel != nil {
		o.ctrlWatchCancel()
		o.ctrlWatchCancel = nil
	}
	if o.ctrlWatcher != nil {
		o.ctrlWatcher.Close()
		o.ctrlWatcher = nil
		o.log.Info("Stopped controller IP watcher")
	}
}

func (o *Orchestrator) reconcileLinkWatcherLocked(ctx context.Context, ifaces []string) {
	if len(ifaces) == 0 {
		o.stopLinkWatcherLocked()
		return
	}
	if o.linkWatcher == nil {
		wCtx, cancel := context.WithCancel(ctx)
		lw := newInterfaceLinkWatcher(ifaces, func(warn bool, format string, args ...any) {
			if warn {
				o.log.Warnf(format, args...)
			} else {
				o.log.Infof(format, args...)
			}
		}, o.recordEvent)
		o.linkWatcher = lw
		o.linkWatchCancel = cancel
		o.log.Infof("Interface link watcher installed: %s", strings.Join(ifaces, ", "))
		lw.initStates()
		go func() {
			if err := lw.Run(wCtx); err != nil && !errors.Is(err, context.Canceled) {
				o.log.Warnf("Interface link watcher stopped: %v", err)
			}
		}()
		return
	}
	if o.linkWatcher.SetInterfaces(ifaces) {
		o.log.Infof("Updated interface link watcher: %s", strings.Join(ifaces, ", "))
	}
}

func (o *Orchestrator) stopLinkWatcherLocked() {
	if o.linkWatchCancel != nil {
		o.linkWatchCancel()
		o.linkWatchCancel = nil
	}
	if o.linkWatcher != nil {
		o.linkWatcher.Close()
		o.linkWatcher = nil
		o.log.Info("Stopped interface link watcher")
	}
}
