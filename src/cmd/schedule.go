package cmd

import (
	"fmt"

	cobra "github.com/spf13/cobra"

	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	schedule "github.com/SaltyMonkey/justclash-go/src/app/schedule"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

func newScheduleCommand(opts *cliOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "schedule",
		Short: "List, synchronize, or remove scheduled jobs in cron",
	}

	cmd.AddCommand(
		&cobra.Command{
			Use:   "list",
			Short: "List current " + constants.DisplayName + " scheduled jobs in cron",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				lines, err := schedule.List(schedule.CrontabPath)
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				if len(lines) == 0 {
					_, err = fmt.Fprintln(out, "No "+constants.DisplayName+" cron jobs found.")
					return err
				}
				for _, line := range lines {
					if _, err := fmt.Fprintln(out, line); err != nil {
						return err
					}
				}
				return nil
			},
		},
		&cobra.Command{
			Use:   "sync",
			Short: "Synchronize scheduled jobs from UCI",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				settings, err := schedule.LoadSettings(opts.configPath)
				if err != nil {
					return err
				}
				res, err := schedule.Sync(cmd.Context(), settings)
				if err != nil {
					return err
				}
				printScheduleResult("synchronized", res)
				return nil
			},
		},
		&cobra.Command{
			Use:   "remove",
			Short: "Remove all " + constants.DisplayName + " scheduled jobs from cron",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				res, err := schedule.Remove(cmd.Context())
				if err != nil {
					return err
				}
				printScheduleResult("removed", res)
				return nil
			},
		},
	)

	return cmd
}

func printScheduleResult(action string, res schedule.Result) {
	if !res.Changed {
		logging.Info("Cron jobs are already up to date.")
		return
	}
	if res.Restarted {
		logging.Infof("Cron jobs %s and cron service restarted.", action)
		return
	}
	logging.Infof("Cron jobs %s (cron service not enabled).", action)
}
