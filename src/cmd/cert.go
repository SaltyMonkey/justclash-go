package cmd

import (
	cobra "github.com/spf13/cobra"

	cert "github.com/SaltyMonkey/justclash-go/src/app/cert"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

func newCertCommand(opts *cliOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cert",
		Short: "Manage controller TLS certificates",
	}

	addPlatformCertCommands(cmd, opts)
	cmd.AddCommand(
		&cobra.Command{
			Use:     "generate <SAN> [SAN ...]",
			Short:   "Generate a self-signed EC certificate (DNS:name or IP:address)",
			Example: commandExamples("cert generate DNS:router.lan IP:192.168.1.1"),
			Args:    cobra.MinimumNArgs(1),
			RunE: func(_ *cobra.Command, args []string) error {
				dest := cert.ResolvePaths(opts.configPath)
				if err := cert.Generate(dest, args); err != nil {
					return err
				}
				logging.Infof("Controller TLS files saved to %s and %s.", dest.CertPath, dest.KeyPath)
				return nil
			},
		},
	)

	return cmd
}
