package cmd

import (
	"fmt"

	cobra "github.com/spf13/cobra"

	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	diag "github.com/SaltyMonkey/justclash-go/src/app/diag"
	sysinfo "github.com/SaltyMonkey/justclash-go/src/app/sysinfo"
)

func newDiagCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "diag",
		Short: "Inspect orchestrator, firewall, routing, and runtime state",
	}

	routesCmd := &cobra.Command{
		Use:   "routes",
		Short: "Inspect " + constants.DisplayName + " policy-routing rules and routes",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out, err := diag.InspectPolicyRouting()
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), out)
			return err
		},
	}

	hwidCmd := &cobra.Command{
		Use:   "hwid",
		Short: "Show Hardware ID (HWID)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			hwid, err := sysinfo.GenerateHWID(cmd.Context())
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), hwid)
			return err
		},
	}

	orchestratorCmd := &cobra.Command{
		Use:   "orchestrator",
		Short: "Inspect orchestrator, Mihomo process, sockets, and runtime state",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out, err := diag.InspectOrchestrator(cmd.Context(), diag.OrchestratorOptions{})
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), out)
			return err
		},
	}

	var fullUnsafe bool
	fullCmd := &cobra.Command{
		Use:   "full",
		Short: fullDiagDescription,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out, err := diag.InspectFull(cmd.Context(), diag.FullOptions{
				Unsafe: fullUnsafe,
			})
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), out)
			return err
		},
	}
	fullCmd.Flags().BoolVar(&fullUnsafe, "unsafe", false, fullDiagUnsafeHelp)

	cmd.AddCommand(orchestratorCmd, fullCmd)
	registerPlatformDiagCommands(cmd)
	cmd.AddCommand(routesCmd, hwidCmd)
	return cmd
}
