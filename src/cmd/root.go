package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"

	cobra "github.com/spf13/cobra"

	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

// Execute runs the root CLI command and returns a process exit code.
func Execute(ctx context.Context) int {
	logging.InitDefaultWithContext(constants.ProgName, isProcdContext(), policy.MaxMihomoLogLineBytes)
	defer logging.Close()

	root := NewRootCommand()
	if err := root.ExecuteContext(ctx); err != nil {
		if errors.Is(err, context.Canceled) {
			return 0
		}
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

type cliOptions struct {
	configPath string
}

const (
	groupService   = "service"
	groupControl   = "control"
	groupConfig    = "config"
	groupResources = "resources"
	groupDiag      = "diag"
)

// NewRootCommand constructs the top-level JustClash command tree.
func NewRootCommand() *cobra.Command {
	opts := &cliOptions{
		configPath: paths.ConfigPath,
	}

	root := &cobra.Command{
		Use:               constants.ProgName,
		Short:             "Transparent proxy manager for OpenWrt based on mihomo",
		Version:           constants.Version,
		SilenceUsage:      true,
		SilenceErrors:     true,
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},
	}

	root.PersistentFlags().StringVar(&opts.configPath, "config", paths.ConfigPath, "Path to the "+constants.DisplayName+" UCI config file")

	root.AddGroup(
		&cobra.Group{ID: groupService, Title: "Service Management:"},
		&cobra.Group{ID: groupControl, Title: "Live Control (requires running orchestrator):"},
		&cobra.Group{ID: groupConfig, Title: "Configuration:"},
		&cobra.Group{ID: groupResources, Title: "Resources:"},
		&cobra.Group{ID: groupDiag, Title: "Diagnostics & Logs:"},
	)

	addGrouped := func(groupID string, cmds ...*cobra.Command) {
		for _, c := range cmds {
			c.GroupID = groupID
			root.AddCommand(c)
		}
	}

	addGrouped(groupService,
		newStartCommand(opts),
		newStopCommand(opts),
		newRuntimeCommand(),
		newScheduleCommand(opts),
		newVersionCommand(),
	)
	addGrouped(groupControl,
		newReloadCommand(),
		newRepairCommand(),
		newBypassCommand(),
	)
	addGrouped(groupConfig,
		newConfigCommand(opts),
		newCertCommand(opts),
	)
	addGrouped(groupResources,
		newResourcesCommand(opts),
	)
	addGrouped(groupDiag,
		newDiagCommand(),
		newLogsCommand(),
		newEventsCommand(),
	)
	root.AddCommand(newDebugCommand())

	return root
}
