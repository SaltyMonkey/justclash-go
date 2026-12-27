package cmd

import (
	"errors"
	"fmt"
	"path/filepath"
	"time"

	cobra "github.com/spf13/cobra"

	config "github.com/SaltyMonkey/justclash-go/src/app/config"
	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

func newConfigCommand(opts *cliOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Initialize, validate, inspect, reset, and edit configuration",
	}

	cmd.AddCommand(
		newConfigInitCommand(opts),
		newConfigValidateCommand(opts),
		newConfigShowCommand(opts),
		newConfigBackupCommand(opts),
		newConfigRestoreCommand(opts),
		newConfigResetCommand(opts),
		newConfigEntryCommand(opts, "proxy", "Manage proxy entries", config.EntryProxy),
		newConfigEntryCommand(opts, "provider", "Manage proxy provider entries", config.EntryProvider),
		newConfigEntryCommand(opts, "group", "Manage proxy group entries", config.EntryGroup),
		newConfigEntryCommand(opts, "inbound", "Manage inbound listener entries", config.EntryInbound),
		newConfigRouteCommand(opts),
		newConfigRulesetCommand(),
	)

	return cmd
}

func newConfigInitCommand(opts *cliOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Initialize API credentials and enforce config file permissions",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			if err := config.EnsureCredentials(opts.configPath); err != nil {
				return err
			}
			if opts.configPath == paths.ConfigPath {
				if err := config.SecurePermissions(); err != nil {
					return err
				}
			}
			logging.Info("Configuration initialized.")
			return nil
		},
	}
}

func newConfigValidateCommand(opts *cliOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "validate",
		Short: "Validate the saved UCI configuration",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			errs, err := config.ValidateFile(opts.configPath)
			if err != nil {
				return err
			}
			if len(errs) > 0 {
				errOut := cmd.ErrOrStderr()
				for _, msg := range errs {
					fmt.Fprintln(errOut, msg)
				}
				return errors.New("configuration validation failed")
			}
			logging.Info("Configuration is valid.")
			return nil
		},
	}
}

func newConfigShowCommand(opts *cliOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "show",
		Short: "Show service or generated Mihomo configuration",
	}

	var serviceUnsafe bool
	serviceCmd := &cobra.Command{
		Use:   "service",
		Short: "Show service configuration",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			content, err := config.ReadServiceConfig(opts.configPath, serviceUnsafe)
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), content)
			return err
		},
	}
	serviceCmd.Flags().BoolVar(&serviceUnsafe, "unsafe", false, "Show unredacted configuration including secrets")

	var mihomoUnsafe bool
	mihomoCmd := &cobra.Command{
		Use:   "mihomo",
		Short: "Show generated Mihomo configuration",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var (
				content string
				err     error
			)
			if mihomoUnsafe {
				content, err = config.ReadMihomoConfig(paths.OutputConfigPath)
			} else {
				content, err = config.ReadMihomoConfigRedacted(paths.OutputConfigPath)
			}
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), content)
			return err
		},
	}
	mihomoCmd.Flags().BoolVar(&mihomoUnsafe, "unsafe", false, "Show unredacted Mihomo configuration including secrets")

	cmd.AddCommand(serviceCmd, mihomoCmd)
	return cmd
}

func newConfigBackupCommand(opts *cliOptions) *cobra.Command {
	var (
		backupDir  string
		backupKeep int
	)
	cmd := &cobra.Command{
		Use:   "backup [path]",
		Short: "Save user configuration files to a tar.gz backup",
		Example: commandExamples(
			"config backup",
			"config backup --dir "+paths.ProgEtcDir+"/backups --keep 5",
			"config backup /root/"+paths.ConfigBackupPrefix+paths.ConfigBackupExt,
		),
		Args: cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			if backupKeep < 0 {
				return errors.New("--keep must be >= 0")
			}
			if backupDir != "" && len(args) == 1 {
				return errors.New("cannot specify both a backup file path and --dir")
			}
			var archivePath string
			pruneDir := paths.ConfigBackupDir
			switch {
			case backupDir != "":
				archivePath = config.DefaultBackupPathInDir(backupDir, constants.Version, time.Now())
				pruneDir = backupDir
			case len(args) == 1:
				archivePath = args[0]
				pruneDir = filepath.Dir(archivePath)
			default:
				archivePath = config.DefaultBackupPath(constants.Version, time.Now())
			}
			archived, err := config.Backup(archivePath, config.BackupOptions{ConfigPath: opts.configPath})
			if err != nil {
				return err
			}
			logging.Infof("Backup saved to %s (%d file(s)).", archivePath, len(archived))
			if backupKeep > 0 {
				removed, err := config.PruneBackups(pruneDir, backupKeep)
				if err != nil {
					return err
				}
				if removed > 0 {
					logging.Infof("Removed %d old backup(s) from %s.", removed, pruneDir)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&backupDir, "dir", "", "Directory for a versioned/dated backup archive")
	cmd.Flags().IntVar(&backupKeep, "keep", 0, "Keep at most N matching backups in the target directory (0 disables pruning)")
	return cmd
}

func newConfigRestoreCommand(opts *cliOptions) *cobra.Command {
	var assumeYes bool
	cmd := &cobra.Command{
		Use:   "restore [path]",
		Short: "Restore user configuration files from a tar.gz backup (defaults to latest in /tmp)",
		Example: commandExamples(
			"config restore",
			"config restore /root/"+paths.ConfigBackupPrefix+paths.ConfigBackupExt+" --yes",
		),
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var (
				archivePath string
				err         error
			)
			if len(args) == 1 {
				archivePath = args[0]
			} else {
				archivePath, err = config.FindLatestBackup(paths.ConfigBackupDir)
				if err != nil {
					return err
				}
			}
			if !assumeYes && !confirmPrompt(cmd, fmt.Sprintf("Restore "+constants.DisplayName+" configuration from %s? [y/N]: ", archivePath)) {
				return nil
			}
			restored, err := config.Restore(archivePath, config.BackupOptions{ConfigPath: opts.configPath})
			if err != nil {
				return err
			}
			logging.Infof("Restored %d file(s) from %s. Restart or reload the service to apply changes.", len(restored), archivePath)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&assumeYes, "yes", "y", false, "Confirm restore without prompting")
	return cmd
}

func newConfigResetCommand(opts *cliOptions) *cobra.Command {
	var assumeYes bool
	cmd := &cobra.Command{
		Use:   "reset",
		Short: "Reset service configuration to default",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !assumeYes && !confirmPrompt(cmd, "Reset the "+constants.DisplayName+" configuration? [y/N]: ") {
				return nil
			}
			bakPath := paths.ConfigBakPath
			if opts.configPath != paths.ConfigPath {
				bakPath = opts.configPath + ".bak"
			}
			backedUp, err := config.Reset(paths.DefaultConfigPath, opts.configPath, bakPath)
			if err != nil {
				return err
			}
			if backedUp {
				logging.Infof("Previous configuration file was saved to %s", bakPath)
			}
			logging.Info("Default settings with a new API password will be applied on the next service restart.")
			return nil
		},
	}
	cmd.Flags().BoolVarP(&assumeYes, "yes", "y", false, "Confirm reset without prompting")
	return cmd
}
