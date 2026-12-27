package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	"github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
)

func TestLastExit(t *testing.T) {
	detail := errors.New("synthetic error detail")
	for _, tc := range []struct {
		reason    string
		component string
		runErr    error
	}{
		{"requested", "", nil},
		{"signal", "", context.Canceled},
		{"internal_failure", "", detail},
		{"wan_timeout", "", &exitError{reason: "wan_timeout", err: detail}},
		{"preflight_failure", "", &exitError{reason: "preflight_failure", err: detail}},
		{"config_failure", "", &exitError{reason: "config_failure", err: detail}},
		{"core_start_failure", "", &exitError{reason: "core_start_failure", err: detail}},
		{"core_restart_limit", "", &exitError{reason: "core_restart_limit", err: detail}},
		{"network_failure", "routing", &exitError{reason: "network_failure", component: "routing", err: detail}},
		{"network_failure", "dnsmasq", &exitError{reason: "network_failure", component: "dnsmasq", err: detail}},
		{"network_failure", "nftables", &exitError{reason: "network_failure", component: "nftables", err: detail}},
	} {
		t.Run(tc.reason+tc.component, func(t *testing.T) {
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			o := &Orchestrator{cancelRun: cancel}
			o.status = Status{
				StartedAt:       time.Now().Add(-time.Minute),
				Restarts:        2,
				LastReloadError: detail.Error(),
			}
			runErr := tc.runErr
			switch tc.reason {
			case "requested":
				o.requestStop(nil)
			case "signal":
				cancel(nil)
			case "network_failure":
				o.requestStop(fmt.Errorf("apply network: %w", errors.Join(runErr, detail)))
				runErr = stopCause(ctx)
			}

			path := filepath.Join(t.TempDir(), paths.LastExitFile)
			before := time.Now().Unix()
			if err := o.saveLastExit(path, ctx, runErr); err != nil {
				t.Fatal(err)
			}
			got, err := jsonutil.DecodeFile[lastExit](path)
			if err != nil {
				t.Fatal(err)
			}
			if got.Reason != tc.reason || got.Component != tc.component || got.Restarts != 2 ||
				got.UptimeSeconds < 60 || got.Timestamp < before || got.Timestamp > time.Now().Unix() {
				t.Fatalf("unexpected exit record: %+v", got)
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), detail.Error()) || strings.Contains(string(raw), `"component"`) != (tc.component != "") {
				t.Fatal("unexpected error details or component in exit record")
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
				t.Fatal("exit record must be private")
			}
		})
	}
}
