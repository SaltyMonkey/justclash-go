package cmd

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	"github.com/SaltyMonkey/justclash-go/src/app/orchestrator"
	"github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
	cobra "github.com/spf13/cobra"
)

type eventOutput struct {
	json     bool
	detailed bool
}

func newEventsCommand() *cobra.Command {
	var limit int
	var output eventOutput
	cmd := &cobra.Command{
		Use:   "events",
		Short: "Show recent events from the running orchestrator",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			list, err := orchestrator.GetEvents(cmd.Context(), paths.ControlSocketPath, limit)
			if err != nil {
				return fmt.Errorf("read orchestrator events: %w", err)
			}
			return output.write(cmd.OutOrStdout(), list)
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 0, "Show the latest N events (0 shows all retained events)")
	cmd.Flags().BoolVar(&output.json, "json", false, "Print the event list as JSON")
	cmd.Flags().BoolVar(&output.detailed, "detailed", false, "Show reconcile stage timings below each event")
	return cmd
}

func (output eventOutput) write(w io.Writer, list orchestrator.EventList) error {
	if output.json {
		data, err := jsonutil.MarshalCompact(list)
		if err != nil {
			return err
		}
		_, err = w.Write(append(data, '\n'))
		return err
	}
	if len(list.Events) == 0 {
		_, err := fmt.Fprintln(w, "No events recorded.")
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tTIME\tEVENT\tATTEMPT\tDURATION\tREASON\tRESOURCES")
	for _, e := range list.Events {
		attempt, duration, reason := "-", "-", e.Reason
		if e.Attempt > 0 {
			attempt = strconv.Itoa(e.Attempt)
		}
		if e.DurationMS > 0 || len(e.Timings) > 0 {
			duration = strconv.FormatInt(e.DurationMS, 10) + "ms"
		}
		if reason == "" {
			reason = "-"
		}
		files := "-"
		if len(e.Resources) > 0 {
			files = strings.Join(e.Resources, ", ")
		}
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%s\n", e.ID, e.Time.Local().Format(time.DateTime), e.Type, attempt, duration, reason, files)
		if output.detailed && len(e.Timings) > 0 {
			writeTimings(tw, e)
		}
	}
	return tw.Flush()
}

func writeTimings(w io.Writer, e orchestrator.Event) {
	// Keep execution order even when the JSON object arrived in a different order.
	for _, stage := range []string{"prepare", "config", "core", "network", "state"} {
		ms, ok := e.Timings[stage+"_ms"]
		if !ok {
			continue
		}
		label := stage
		if stage == "config" && e.ConfigReused {
			label += " (reused)"
		}
		fmt.Fprintf(w, "\t\t  %s\t\t%dms\t\t\n", label, ms)
	}
}
