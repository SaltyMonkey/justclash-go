package cmd

import (
	cobra "github.com/spf13/cobra"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	orchestrator "github.com/SaltyMonkey/justclash-go/src/app/orchestrator"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

func newReloadCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "reload",
		Short: "Reconcile configuration changes without unnecessary restarts",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := orchestrator.SendControl(cmd.Context(), paths.ControlSocketPath, "reload"); err != nil {
				return err
			}
			logging.Info("Reload signal sent.")
			return nil
		},
	}
}
