package orchestrator

import (
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
)

// EventType identifies an orchestrator lifecycle or operation event.
type EventType string

const (
	eventServiceStarted        EventType = "service.started"
	eventCoreStarted           EventType = "core.started"
	eventCoreExited            EventType = "core.exited"
	eventCoreUnresponsive      EventType = "core.unresponsive"
	eventCoreRecoveryScheduled EventType = "core.recovery_scheduled"
	eventCoreRecovered         EventType = "core.recovered"
	eventCoreRecoveryCancelled EventType = "core.recovery_cancelled"
	eventCoreRecoveryFailed    EventType = "core.recovery_failed"
	eventCoreRestartLimit      EventType = "core.restart_limit"
	eventReloadSucceeded       EventType = "reload.succeeded"
	eventReloadFailed          EventType = "reload.failed"
	eventRepairSucceeded       EventType = "repair.succeeded"
	eventRepairFailed          EventType = "repair.failed"
	eventNetworkFailed         EventType = "network.failed"
	eventBypassEnabled         EventType = "bypass.enabled"
	eventBypassDisabled        EventType = "bypass.disabled"
	eventDataUpdated           EventType = "data.updated"
	eventDataUpdateFailed      EventType = "data.update_failed"
	eventBackupCreated         EventType = "backup.created"
	eventBackupFailed          EventType = "backup.failed"
	eventInterfaceUp           EventType = "interface.up"
	eventInterfaceDown         EventType = "interface.down"
	eventInterfaceMissing      EventType = "interface.missing"
)

// Event holds structured metadata only. Never copy raw errors or configuration into Reason.
type Event struct {
	ID           uint64           `json:"id"`
	Time         time.Time        `json:"time"`
	Type         EventType        `json:"type"`
	Reason       string           `json:"reason,omitempty"`
	Attempt      int              `json:"attempt,omitzero"`
	DurationMS   int64            `json:"duration_ms,omitzero"`
	Resources    []string         `json:"resources,omitempty"`
	ConfigReused bool             `json:"config_reused,omitzero"`
	Timings      map[string]int64 `json:"timings,omitempty"`
}

// EventList is the response to GET /events, ordered oldest first.
type EventList struct {
	Events []Event `json:"events"`
}

type eventHistory struct {
	mu     sync.RWMutex
	buffer [policy.EventHistoryCapacity]Event
	next   int
	count  int
	lastID uint64
}

func (h *eventHistory) add(event Event) {
	event.Resources = slices.Clone(event.Resources)
	event.Timings = maps.Clone(event.Timings)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.lastID++
	event.ID = h.lastID
	event.Time = time.Now().UTC()
	h.buffer[h.next] = event
	h.next = (h.next + 1) % policy.EventHistoryCapacity
	if h.count < policy.EventHistoryCapacity {
		h.count++
	}
}

// Copy before encoding so a slow reader never holds up a writer.
func (h *eventHistory) snapshot(limit int) []Event {
	h.mu.RLock()
	defer h.mu.RUnlock()
	n := h.count
	if limit > 0 {
		n = min(n, limit)
	}
	events := make([]Event, n)
	start := (h.next - n + policy.EventHistoryCapacity) % policy.EventHistoryCapacity
	copied := copy(events, h.buffer[start:])
	copy(events[copied:], h.buffer[:])
	for i := range events {
		events[i].Resources = slices.Clone(events[i].Resources)
		events[i].Timings = maps.Clone(events[i].Timings)
	}
	return events
}

func (o *Orchestrator) recordEvent(event Event) {
	o.events.add(event)
}

func (o *Orchestrator) recordResult(start time.Time, success, failure EventType, err error) {
	kind := success
	if err != nil {
		kind = failure
	}
	o.recordEvent(Event{Type: kind, DurationMS: time.Since(start).Milliseconds()})
}
