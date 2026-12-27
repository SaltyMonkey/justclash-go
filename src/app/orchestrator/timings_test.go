package orchestrator

import (
	"errors"
	"maps"
	"testing"
	"testing/synctest"
	"time"
)

func TestReconcileTimings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		timer := newReconcileTimer()
		time.Sleep(2 * time.Millisecond)
		timer.next("config_ms")
		time.Sleep(300 * time.Microsecond)
		timer.configReused = true
		timer.next("network_ms")
		time.Sleep(7 * time.Millisecond)
		timer.next("state_ms")
		time.Sleep(time.Millisecond)
		event := timer.finish(nil)
		want := map[string]int64{"prepare_ms": 2, "config_ms": 0, "network_ms": 7, "state_ms": 1}
		if !event.ConfigReused || event.Reason != "" || event.DurationMS != 10 || !maps.Equal(event.Timings, want) {
			t.Fatal("incorrect timings for reused configuration")
		}
		var h eventHistory
		h.add(event)
		event.Timings["state_ms"] = 99
		h.snapshot(1)[0].Timings["prepare_ms"] = 99
		if !maps.Equal(h.snapshot(1)[0].Timings, want) {
			t.Fatal("timings alias the event history")
		}
	})
}

func TestReconcileFailureTimings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		timer := newReconcileTimer()
		timer.next("config_ms")
		timer.next("core_ms")
		time.Sleep(5 * time.Millisecond)
		event := timer.finish(errors.New("test failure"))
		if event.Reason != "core" || event.DurationMS != 5 || event.Timings["core_ms"] != 5 || len(event.Timings) != 3 {
			t.Fatal("missing or unexpected failure stage")
		}
	})
}

func TestStartupTimings(t *testing.T) {
	for _, stop := range []bool{false, true} {
		o := &Orchestrator{}
		o.initStatus()
		o.stopRequested.Store(stop)
		o.markRunning(Event{DurationMS: 3, Timings: map[string]int64{"prepare_ms": 3}})
		events := o.events.snapshot(0)
		if stop {
			if len(events) != 0 || o.statusSnapshot().State == "running" {
				t.Fatal("startup raced past stop")
			}
		} else if len(events) != 1 || events[0].Type != eventServiceStarted || events[0].Timings["prepare_ms"] != 3 {
			t.Fatal("missing startup timings")
		}
	}
}
