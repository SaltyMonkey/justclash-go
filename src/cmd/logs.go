package cmd

import (
	"fmt"

	cobra "github.com/spf13/cobra"

	constants "github.com/SaltyMonkey/justclash-go/src/app/constants"
	logs "github.com/SaltyMonkey/justclash-go/src/app/logs"
)

func newLogsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "logs",
		Short: "Show or follow " + constants.DisplayName + " logs",
	}

	cmd.AddCommand(
		&cobra.Command{
			Use:     "service [N]",
			Aliases: []string{"system"},
			Short:   "Show last N " + constants.DisplayName + " entries from the system log",
			Args:    cobra.MaximumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				rawLines := ""
				if len(args) == 1 {
					rawLines = args[0]
				}
				limit, err := logs.ParseLinesArg(rawLines)
				if err != nil {
					return err
				}

				lines, err := logs.Tail(cmd.Context(), constants.ProgName, limit)
				if err != nil {
					return err
				}

				out := cmd.OutOrStdout()
				for _, line := range lines {
					if _, err := fmt.Fprintln(out, line); err != nil {
						return err
					}
				}
				return nil
			},
		},
		&cobra.Command{
			Use:   "follow",
			Short: "Follow " + constants.DisplayName + " entries in the system log",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return logs.Follow(cmd.Context(), constants.ProgName, cmd.OutOrStdout(), cmd.ErrOrStderr())
			},
		},
	)

	return cmd
}
