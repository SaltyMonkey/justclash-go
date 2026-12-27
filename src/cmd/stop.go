package cmd

import (
	cobra "github.com/spf13/cobra"

	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	orchestrator "github.com/SaltyMonkey/justclash-go/src/app/orchestrator"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

func newStopCommand(opts *cliOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Stop the " + constants.DisplayName + " service and clean up runtime state",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := orchestrator.Stop(cmd.Context(), orchestrator.Options{
				ConfigPath: opts.configPath,
				Logger:     logging.Default(),
			}); err != nil {
				return err
			}
			logging.Info("Service stopped.")
			return nil
		},
	}
}
