package cmd

import (
	cobra "github.com/spf13/cobra"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	orchestrator "github.com/SaltyMonkey/justclash-go/src/app/orchestrator"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

func newRepairCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "repair",
		Short: "Reapply policy routing, nftables, and dnsmasq without restarting Mihomo",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := orchestrator.SendControl(cmd.Context(), paths.ControlSocketPath, "repair"); err != nil {
				return err
			}
			logging.Info("Network layer repaired.")
			return nil
		},
	}
}
