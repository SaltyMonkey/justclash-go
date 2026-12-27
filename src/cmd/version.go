package cmd

import (
	"fmt"

	cobra "github.com/spf13/cobra"

	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	core "github.com/SaltyMonkey/justclash-go/src/app/core"
)

func newVersionCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "version",
		Short: "Show " + constants.DisplayName + " or Mihomo version information",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), constants.Version)
			return err
		},
	}

	cmd.AddCommand(
		&cobra.Command{
			Use:   "package",
			Short: "Show " + constants.DisplayName + " package version",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				_, err := fmt.Fprintln(cmd.OutOrStdout(), constants.Version)
				return err
			},
		},
		&cobra.Command{
			Use:   "core",
			Short: "Show Mihomo core version",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				ver := core.ReadVersion(cmd.Context(), paths.CorePath)
				_, err := fmt.Fprintln(cmd.OutOrStdout(), ver)
				return err
			},
		},
	)

	return cmd
}
