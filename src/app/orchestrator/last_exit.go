package orchestrator

import (
	"context"
	"errors"
	"time"

	"github.com/SaltyMonkey/justclash-go/src/internal/fsutil"
	"github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
)

// Keep the underlying error available to callers, but never serialize its text.
type exitError struct {
	reason    string
	component string
	err       error
}

func (e *exitError) Error() string { return e.err.Error() }
func (e *exitError) Unwrap() error { return e.err }

type lastExit struct {
	Reason        string `json:"reason"`
	Component     string `json:"component,omitempty"`
	Timestamp     int64  `json:"timestamp"`
	UptimeSeconds int64  `json:"uptime_seconds"`
	Restarts      int    `json:"restarts"`
}

func (o *Orchestrator) saveLastExit(path string, ctx context.Context, runErr error) error {
	st := o.statusSnapshot()
	record := lastExit{
		Reason:        "internal_failure",
		Timestamp:     time.Now().Unix(),
		UptimeSeconds: st.UptimeSeconds,
		Restarts:      st.Restarts,
	}
	switch {
	case runErr == nil && o.stopRequested.Load():
		record.Reason = "requested"
	case ctx.Err() != nil && !o.stopRequested.Load():
		record.Reason = "signal"
	default:
		if failure, ok := errors.AsType[*exitError](runErr); ok {
			record.Reason = failure.reason
			record.Component = failure.component
		}
	}
	raw, err := jsonutil.MarshalCompact(record)
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, raw, fsutil.FileModePrivate)
}
