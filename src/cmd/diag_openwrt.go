package cmd

import (
	"fmt"

	cobra "github.com/spf13/cobra"

	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	diag "github.com/SaltyMonkey/justclash-go/src/app/diag"
)

const (
	fullDiagDescription = "Run full runtime diagnostics (include HWID, nftables elements, and rule expressions with --unsafe)"
	fullDiagUnsafeHelp  = "Show HWID, individual elements of named nftables sets, and terse rule expressions"
)

func registerPlatformDiagCommands(cmd *cobra.Command) {
	var nftUnsafe bool
	nftCmd := &cobra.Command{
		Use:   "nft",
		Short: "Inspect the " + constants.DisplayName + " nftables table (include set elements and rule expressions with --unsafe)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out, err := diag.InspectNFTables(cmd.Context(), defaults.NFTableName, nftUnsafe)
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), out)
			return err
		},
	}
	nftCmd.Flags().BoolVar(&nftUnsafe, "unsafe", false, "Show individual elements of named sets and terse rule expressions")
	cmd.AddCommand(nftCmd)
}
