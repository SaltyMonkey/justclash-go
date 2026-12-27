package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
	unixhttp "github.com/SaltyMonkey/justclash-go/src/internal/unixhttp"
)

var (
	errControlNotReady = errors.New("orchestrator is not ready for reload")
	errControlBusy     = errors.New("operation is already in progress")
)

// Status holds live orchestrator state returned by GET /status over control.sock.
type Status struct {
	State             string    `json:"state"`
	OrchestratorPID   int       `json:"orchestrator_pid"`
	MihomoPID         int       `json:"mihomo_pid"`
	StartedAt         time.Time `json:"started_at"`
	UptimeSeconds     int64     `json:"uptime_seconds"`
	CoreUptimeSeconds int64     `json:"core_uptime_seconds"`
	Restarts          int       `json:"restarts"`
	ConfigFingerprint string    `json:"config_fingerprint,omitempty"`
	ActiveRulesets    []string  `json:"active_rulesets,omitempty"`
	LastReloadAt      time.Time `json:"last_reload_at,omitzero"`
	LastReloadError   string    `json:"last_reload_error,omitempty"`
	Bypassed          bool      `json:"bypassed,omitzero"`
}

// SendControl sends "reload", "repair", "core/restart", "stop", "bypass/on", "bypass/off", "data/update", or "backup" to a running orchestrator over its control Unix socket.
func SendControl(ctx context.Context, socketPath, action string) error {
	timeout := policy.ControlActionTimeout
	switch action {
	case "reload", "repair", "core/restart", "bypass/on", "bypass/off":
	case "stop", "data/update":
		timeout = policy.ControlStopTimeout
	case "backup":
		timeout = policy.ControlBackupTimeout
	default:
		return fmt.Errorf("unsupported control action %q", action)
	}
	statusCode, body, err := unixhttp.Do(ctx, socketPath, http.MethodPost, "/"+action, nil, timeout, policy.MaxControlActionBytes)
	if err != nil {
		return err
	}
	if statusCode != http.StatusOK && statusCode != http.StatusNoContent && statusCode != http.StatusAccepted {
		if len(body) > 0 {
			return fmt.Errorf("control %s returned HTTP %d: %s", action, statusCode, string(body))
		}
		return fmt.Errorf("control %s returned HTTP %d", action, statusCode)
	}
	return nil
}

// GetStatus queries GET /status on a running orchestrator's control Unix socket.
func GetStatus(ctx context.Context, socketPath string) (Status, error) {
	return unixhttp.DoDecode[Status](ctx, socketPath, "/status", policy.ControlStatusTimeout, policy.MaxControlBodyBytes, policy.MaxSocketErrorBytes)
}

// GetEvents reads the latest events from the current orchestrator. Zero requests all retained events.
func GetEvents(ctx context.Context, socketPath string, limit int) (EventList, error) {
	if limit < 0 {
		return EventList{}, fmt.Errorf("event limit must be non-negative")
	}
	path := "/events"
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	return unixhttp.DoDecode[EventList](ctx, socketPath, path, policy.ControlStatusTimeout, policy.MaxControlBodyBytes, policy.MaxSocketErrorBytes)
}

type controlHandlers struct {
	onEvents                func(int) []Event
	onReload                func() error
	onRepair                func() error
	onCoreRestart           func() error
	onBypassOn              func() error
	onBypassOff             func() error
	onDataUpdate            func() error
	onBackup                func() error
	onConfigServiceRedacted func() (string, error)
	onConfigMihomoRedacted  func() (string, error)
	onStop                  func()
	onStatus                func() Status
}

func startControlServer(socketPath string, h controlHandlers) (*http.Server, net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(socketPath), 0o700); err != nil {
		return nil, nil, fmt.Errorf("create control socket dir for %q: %w", socketPath, err)
	}
	_ = os.Remove(socketPath)
	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, nil, fmt.Errorf("listen control socket %q: %w", socketPath, err)
	}
	if err := os.Chmod(socketPath, 0o600); err != nil {
		_ = ln.Close()
		_ = os.Remove(socketPath)
		return nil, nil, fmt.Errorf("chmod control socket %q: %w", socketPath, err)
	}

	srv := &http.Server{
		Handler:           newControlMux(h),
		ReadHeaderTimeout: policy.ControlReadHeaderTimeout,
	}
	go func() {
		_ = srv.Serve(ln)
	}()
	return srv, ln, nil
}

func newControlMux(h controlHandlers) *http.ServeMux {
	mux := http.NewServeMux()
	writeControlError := func(w http.ResponseWriter, err error) {
		code := http.StatusInternalServerError
		switch {
		case errors.Is(err, errControlNotReady):
			code = http.StatusServiceUnavailable
		case errors.Is(err, errControlBusy):
			code = http.StatusConflict
		}
		http.Error(w, err.Error(), code)
	}
	handleAction := func(fn func() error, success int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			if fn != nil {
				if err := fn(); err != nil {
					writeControlError(w, err)
					return
				}
			}
			w.WriteHeader(success)
		}
	}
	handleText := func(fn func() (string, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			if fn == nil {
				http.Error(w, "handler unavailable", http.StatusInternalServerError)
				return
			}
			out, err := fn()
			if err != nil {
				writeControlError(w, err)
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(out))
		}
	}
	writeJSON := func(w http.ResponseWriter, value any) {
		data, err := jsonutil.MarshalCompact(value)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	}
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) {
		var st Status
		if h.onStatus != nil {
			st = h.onStatus()
		}
		writeJSON(w, st)
	})
	mux.HandleFunc("GET /events", func(w http.ResponseWriter, r *http.Request) {
		if h.onEvents == nil {
			writeControlError(w, errControlNotReady)
			return
		}
		params, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(params["limit"]) > 1 {
			http.Error(w, "invalid events query", http.StatusBadRequest)
			return
		}
		limit := 0
		if params.Has("limit") {
			limit, err = strconv.Atoi(params.Get("limit"))
			if err != nil || limit < 0 {
				http.Error(w, "invalid event limit", http.StatusBadRequest)
				return
			}
		}
		writeJSON(w, EventList{Events: h.onEvents(limit)})
	})
	mux.HandleFunc("GET /config/service/redacted", handleText(h.onConfigServiceRedacted))
	mux.HandleFunc("GET /config/mihomo/redacted", handleText(h.onConfigMihomoRedacted))
	mux.HandleFunc("POST /reload", handleAction(h.onReload, http.StatusOK))
	mux.HandleFunc("POST /repair", handleAction(h.onRepair, http.StatusOK))
	mux.HandleFunc("POST /core/restart", handleAction(h.onCoreRestart, http.StatusOK))
	mux.HandleFunc("POST /bypass/on", handleAction(h.onBypassOn, http.StatusOK))
	mux.HandleFunc("POST /bypass/off", handleAction(h.onBypassOff, http.StatusOK))
	mux.HandleFunc("POST /backup", handleAction(h.onBackup, http.StatusOK))
	mux.HandleFunc("POST /data/update", handleAction(h.onDataUpdate, http.StatusAccepted))
	mux.HandleFunc("POST /stop", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		if h.onStop != nil {
			h.onStop()
		}
	})

	return mux
}
