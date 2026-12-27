package cmd

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/SaltyMonkey/justclash-go/src/app/orchestrator"
	"github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
)

func TestEventsOutput(t *testing.T) {
	list := orchestrator.EventList{Events: []orchestrator.Event{
		{ID: 7, Type: "core.recovery_failed", Attempt: 2, DurationMS: 5200, Reason: "start_failed"},
		{ID: 8, Type: "data.updated", Resources: []string{"rulesets.json", "doh.json"}},
	}}
	var out bytes.Buffer
	if err := (eventOutput{}).write(&out, list); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"core.recovery_failed", "5200ms", "start_failed", "rulesets.json, doh.json"} {
		if !strings.Contains(out.String(), part) {
			t.Fatalf("missing %s", part)
		}
	}
	out.Reset()
	if err := (eventOutput{json: true}).write(&out, list); err != nil {
		t.Fatal(err)
	}
	got, err := jsonutil.Decode[orchestrator.EventList](out.Bytes())
	if err != nil || len(got.Events) != 2 || got.Events[0].ID != 7 || !slices.Equal(got.Events[1].Resources, list.Events[1].Resources) || bytes.Count(out.Bytes(), []byte("resources")) != 1 {
		t.Fatal("invalid JSON output")
	}
}

func TestDetailedEventTimings(t *testing.T) {
	list := orchestrator.EventList{Events: []orchestrator.Event{{
		Type: "reload.succeeded", ConfigReused: true, DurationMS: 14,
		Timings: map[string]int64{"network_ms": 10, "config_ms": 4, "prepare_ms": 0, "state_ms": 0},
	}}}
	var out bytes.Buffer
	compact := eventOutput{}
	if err := compact.write(&out, list); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "prepare") {
		t.Fatal("compact output contains stages")
	}
	out.Reset()
	detail := eventOutput{detailed: true}
	if err := detail.write(&out, list); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if strings.Contains(text, "core") {
		t.Fatal("skipped core stage shown")
	}
	for _, part := range []string{"prepare", "0ms", "config (reused)", "4ms", "network", "10ms", "state"} {
		_, rest, ok := strings.Cut(text, part)
		if !ok {
			t.Fatalf("missing or misplaced %q", part)
		}
		text = rest
	}
	out.Reset()
	detail.json = true
	if err := detail.write(&out, list); err != nil {
		t.Fatal(err)
	}
	decoded, err := jsonutil.Decode[orchestrator.EventList](out.Bytes())
	if err != nil || len(decoded.Events) != 1 || !decoded.Events[0].ConfigReused || len(decoded.Events[0].Timings) != 4 {
		t.Fatal("missing timing metadata")
	}
}
