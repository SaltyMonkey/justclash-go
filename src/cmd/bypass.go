package cmd

import (
	cobra "github.com/spf13/cobra"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	orchestrator "github.com/SaltyMonkey/justclash-go/src/app/orchestrator"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

func newBypassCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "bypass",
		Short: "Temporarily pause or resume traffic interception without stopping Mihomo",
	}

	makeSub := func(use, action, short, msg string) *cobra.Command {
		return &cobra.Command{
			Use:   use,
			Short: short,
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				if err := orchestrator.SendControl(cmd.Context(), paths.ControlSocketPath, action); err != nil {
					return err
				}
				logging.Info(msg)
				return nil
			},
		}
	}

	cmd.AddCommand(
		makeSub("on", "bypass/on", "Pause nftables, policy routing, and dnsmasq interception", "Bypass mode enabled."),
		makeSub("off", "bypass/off", "Restore nftables, policy routing, and dnsmasq interception", "Bypass mode disabled."),
	)
	return cmd
}
