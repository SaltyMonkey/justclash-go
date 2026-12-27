package orchestrator

import (
	"os"
	"time"
)

func (o *Orchestrator) initStatus() {
	o.statusMu.Lock()
	o.status = Status{
		State:           "starting",
		OrchestratorPID: os.Getpid(),
		StartedAt:       time.Now().UTC(),
	}
	o.coreStatusStart = time.Time{}
	o.statusMu.Unlock()
}

func (o *Orchestrator) markRunning(startup Event) {
	o.statusMu.Lock()
	defer o.statusMu.Unlock()
	// A stop can race with the final transition out of startup.
	if o.stopRequested.Load() || o.status.State != "starting" {
		return
	}
	o.status.State = "running"
	startup.Type = eventServiceStarted
	o.recordEvent(startup)
}

func (o *Orchestrator) setStatusState(state string) {
	o.statusMu.Lock()
	o.status.State = state
	o.statusMu.Unlock()
}

func (o *Orchestrator) setStatusBypassed(bypassed bool) {
	o.statusMu.Lock()
	if o.status.Bypassed != bypassed {
		o.status.Bypassed = bypassed
		kind := eventBypassDisabled
		if bypassed {
			kind = eventBypassEnabled
		}
		o.recordEvent(Event{Type: kind})
	}
	o.statusMu.Unlock()
}

func (o *Orchestrator) setStatusMihomoPID(pid int) {
	o.statusMu.Lock()
	o.status.MihomoPID = pid
	if pid > 0 {
		o.coreStatusStart = time.Now().UTC()
	} else {
		o.coreStatusStart = time.Time{}
	}
	o.statusMu.Unlock()
}

func (o *Orchestrator) recordCoreRestart() {
	o.statusMu.Lock()
	o.status.Restarts++
	o.statusMu.Unlock()
}

func (o *Orchestrator) recordReconcileStatus(isInitial bool, fingerprint string, rulesetNames []string, err error) {
	o.statusMu.Lock()
	defer o.statusMu.Unlock()
	if err != nil {
		if !isInitial {
			o.status.LastReloadAt = time.Now().UTC()
			o.status.LastReloadError = err.Error()
		}
		return
	}
	o.status.ConfigFingerprint = fingerprint
	o.status.ActiveRulesets = append([]string(nil), rulesetNames...)
	if !isInitial {
		o.status.LastReloadAt = time.Now().UTC()
		o.status.LastReloadError = ""
	}
}

func (o *Orchestrator) statusSnapshot() Status {
	o.statusMu.RLock()
	st := o.status
	if len(o.status.ActiveRulesets) > 0 {
		st.ActiveRulesets = append([]string(nil), o.status.ActiveRulesets...)
	}
	coreStart := o.coreStatusStart
	o.statusMu.RUnlock()
	if !st.StartedAt.IsZero() {
		st.UptimeSeconds = max(int64(time.Since(st.StartedAt).Seconds()), 0)
	}
	if !coreStart.IsZero() && st.MihomoPID > 0 {
		st.CoreUptimeSeconds = max(int64(time.Since(coreStart).Seconds()), 0)
	}
	return st
}
