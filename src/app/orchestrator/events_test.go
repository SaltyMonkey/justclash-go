package orchestrator

import (
	"errors"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	"github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestEventHistory(t *testing.T) {
	var h eventHistory
	if events := h.snapshot(0); events == nil || len(events) != 0 {
		t.Fatal("expected empty array")
	}
	for i := 1; i <= policy.EventHistoryCapacity+3; i++ {
		h.add(Event{Type: eventCoreStarted})
	}
	for _, limit := range []int{0, 1, 5, 64, 1000} {
		got := h.snapshot(limit)
		n := policy.EventHistoryCapacity
		if limit > 0 {
			n = min(n, limit)
		}
		if len(got) != n {
			t.Fatalf("limit %d returned %d", limit, len(got))
		}
		for i, e := range got {
			if e.ID != uint64(policy.EventHistoryCapacity+4-n+i) || e.Time.IsZero() || e.Time.Location() != time.UTC {
				t.Fatal("invalid id or timestamp")
			}
		}
		got[n-1].ID = 0
	}
	if h.snapshot(1)[0].ID == 0 {
		t.Fatal("snapshot aliases history")
	}
}

func TestEventHistoryConcurrent(t *testing.T) {
	var h eventHistory
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 100 {
				h.add(Event{Type: eventCoreStarted})
				events := h.snapshot(8)
				for i := 1; i < len(events); i++ {
					if events[i].ID != events[i-1].ID+1 {
						t.Error("non-consecutive IDs")
						return
					}
				}
			}
		})
	}
	wg.Wait()
	if h.snapshot(1)[0].ID != 400 {
		t.Fatal("lost event")
	}
}

func TestEventTransitions(t *testing.T) {
	o := &Orchestrator{}
	o.initStatus()
	for _, state := range []bool{false, true, true, false, false} {
		o.markRunning(Event{Timings: map[string]int64{"prepare_ms": 1}})
		o.setStatusBypassed(state)
	}
	o.recordResult(time.Now(), eventRepairSucceeded, eventRepairFailed, errors.New("private test detail"))
	got := o.events.snapshot(0)
	want := []EventType{eventServiceStarted, eventBypassEnabled, eventBypassDisabled, eventRepairFailed}
	if len(got) != len(want) {
		t.Fatalf("got %d transitions", len(got))
	}
	for i, e := range got {
		if e.Type != want[i] || e.Reason != "" {
			t.Fatal("unexpected event or raw error")
		}
	}
}

func TestEventsEndpoint(t *testing.T) {
	o := &Orchestrator{}
	mux := newControlMux(controlHandlers{onEvents: o.events.snapshot})
	get := func(path string, code int) []Event {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != code {
			t.Fatalf("%s returned %d", path, w.Code)
		}
		if code != http.StatusOK {
			return nil
		}
		list, err := jsonutil.Decode[EventList](w.Body.Bytes())
		if err != nil || list.Events == nil {
			t.Fatal("expected events array")
		}
		return list.Events
	}
	get("/events", 200)
	for _, q := range []string{"-1", "bad", "", "1&limit=2", "18446744073709551616"} {
		get("/events?limit="+q, 400)
	}
	o.recordEvent(Event{Type: eventCoreExited})
	o.recordEvent(Event{Type: eventCoreRecoveryScheduled, Attempt: 1})
	o.mu.Lock()
	defer o.mu.Unlock()
	if events := get("/events?limit=1", 200); len(events) != 1 || events[0].ID != 2 || events[0].Attempt != 1 {
		t.Fatal("wrong latest event")
	}
	for _, q := range []string{"0", "1000"} {
		if len(get("/events?limit="+q, 200)) != 2 {
			t.Fatal("expected all events")
		}
	}
}

func TestGetEventsSocket(t *testing.T) {
	var h eventHistory
	h.add(Event{Type: eventServiceStarted})
	names := []string{"rulesets.json", "doh.json"}
	h.add(Event{Type: eventDataUpdated, Resources: names})
	names[0] = "changed"
	h.snapshot(1)[0].Resources[1] = "changed"
	path := filepath.Join(t.TempDir(), "e.sock")
	srv, ln, err := startControlServer(path, controlHandlers{onEvents: h.snapshot})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	defer srv.Close()
	got, err := GetEvents(t.Context(), path, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Events) != 1 || got.Events[0].ID != 2 {
		t.Fatal("socket limit ignored")
	}
	if !slices.Equal(got.Events[0].Resources, []string{"rulesets.json", "doh.json"}) {
		t.Fatal("resource names lost or aliased")
	}
}
