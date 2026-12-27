package cmd

import (
	"fmt"

	cobra "github.com/spf13/cobra"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	core "github.com/SaltyMonkey/justclash-go/src/app/core"
	resources "github.com/SaltyMonkey/justclash-go/src/app/resources"
	sysinfo "github.com/SaltyMonkey/justclash-go/src/app/sysinfo"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

func newResourcesCommand(opts *cliOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "resources",
		Short: "Manage Mihomo core and service data",
	}

	cmd.AddCommand(
		newResourcesCoreCommand(opts),
		newResourcesDataCommand(opts),
	)

	return cmd
}

func newResourcesCoreCommand(opts *cliOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "core",
		Short: "Check, update, or remove the Mihomo binary",
	}

	var assumeYes bool
	removeCmd := &cobra.Command{
		Use:   "remove",
		Short: "Remove the installed Mihomo binary",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !assumeYes && !confirmPrompt(cmd, "Remove the Mihomo core? [y/N]: ") {
				return nil
			}
			if err := core.RemoveBinary(paths.CorePath); err != nil {
				return err
			}
			logging.Info("Mihomo is removed.")
			return nil
		},
	}
	removeCmd.Flags().BoolVarP(&assumeYes, "yes", "y", false, "Confirm removal without prompting")

	var atomicInstall bool
	updateCmd := &cobra.Command{
		Use:   "update",
		Short: "Update Mihomo if a newer version is available",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			src := core.LoadSourceConfig(opts.configPath)
			osArch := sysinfo.ReadOSRelease().Arch
			logging.Info("Checking for Mihomo updates...")
			res, updated, err := core.Update(
				cmd.Context(),
				nil,
				src,
				paths.CoreWorkdirPath,
				paths.CorePath,
				osArch,
				atomicInstall,
			)
			if err != nil {
				return err
			}
			if !updated {
				logging.Infof("Mihomo is already up-to-date (%s).", res.Installed)
				return nil
			}
			logging.Infof("Mihomo updated to %s.", res.Available)
			return nil
		},
	}
	updateCmd.Flags().BoolVar(&atomicInstall, "atomic", false, "Replace the Mihomo binary atomically via a temp file and rename (requires space for two copies)")

	cmd.AddCommand(
		&cobra.Command{
			Use:   "check",
			Short: "Show installed and available Mihomo versions",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				src := core.LoadSourceConfig(opts.configPath)
				res, err := core.Check(cmd.Context(), nil, src, paths.CorePath)
				if err != nil {
					return err
				}
				_, err = fmt.Fprintf(
					cmd.OutOrStdout(),
					"Installed Mihomo version: %s\nAvailable Mihomo version: %s\n",
					res.Installed,
					res.Available,
				)
				return err
			},
		},
		updateCmd,
		removeCmd,
	)

	return cmd
}

func newResourcesDataCommand(opts *cliOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "data",
		Short: "Manage built-in service data files",
	}

	cmd.AddCommand(&cobra.Command{
		Use:   "update",
		Short: "Update built-in service JSON data files",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			baseURL := resources.LoadBaseURL(opts.configPath)
			return resources.UpdateAll(cmd.Context(), nil, baseURL, resources.DefaultTargets(), func(target resources.Target) {
				logging.Infof("%s updated.", target.Label)
			})
		},
	})

	return cmd
}
