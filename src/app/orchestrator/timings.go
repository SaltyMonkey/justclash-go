package orchestrator

import (
	"strings"
	"time"
)

// A missing stage was skipped. Zero means the stage took less than a millisecond.
type reconcileTimer struct {
	started      time.Time
	since        time.Time
	stage        string
	timings      map[string]int64
	configReused bool
}

func newReconcileTimer() reconcileTimer {
	now := time.Now()
	return reconcileTimer{started: now, since: now, stage: "prepare_ms", timings: make(map[string]int64, 5)}
}

// Each transition closes the preceding stage using the same clock reading.
func (t *reconcileTimer) next(stage string) {
	now := time.Now()
	t.timings[t.stage] = now.Sub(t.since).Milliseconds()
	t.stage, t.since = stage, now
}

func (t *reconcileTimer) finish(err error) Event {
	now := time.Now()
	t.timings[t.stage] = now.Sub(t.since).Milliseconds()
	event := Event{
		DurationMS:   now.Sub(t.started).Milliseconds(),
		Timings:      t.timings,
		ConfigReused: t.configReused,
	}
	if err != nil {
		event.Reason = strings.TrimSuffix(t.stage, "_ms")
	}
	return event
}
