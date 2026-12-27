package orchestrator

import (
	"context"
	"errors"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
)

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
