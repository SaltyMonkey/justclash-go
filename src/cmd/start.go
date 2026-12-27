package cmd

import (
	cobra "github.com/spf13/cobra"

	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	orchestrator "github.com/SaltyMonkey/justclash-go/src/app/orchestrator"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

func newStartCommand(opts *cliOptions) *cobra.Command {
	return &cobra.Command{
		Use:     "start",
		Aliases: []string{"run"},
		Short:   "Start the " + constants.DisplayName + " service orchestrator",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			orch := orchestrator.New(orchestrator.Options{
				ConfigPath: opts.configPath,
				Procd:      isProcdContext(),
				WaitWANMax: parseSecondsEnv("ENV_JUSTCLASH_WAIT_WAN_MAX"),
				BootDelay:  parseSecondsEnv("ENV_JUSTCLASH_BOOT_DELAY"),
				Logger:     logging.Default(),
			})
			return orch.Run(cmd.Context())
		},
	}
}
