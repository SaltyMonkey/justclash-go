package cmd

import (
	cobra "github.com/spf13/cobra"

	cert "github.com/SaltyMonkey/justclash-go/src/app/cert"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

func addPlatformCertCommands(cmd *cobra.Command, opts *cliOptions) {
	cmd.AddCommand(
		&cobra.Command{
			Use:   "uhttpd",
			Short: "Copy the uhttpd certificate and key as PEM",
			Args:  cobra.NoArgs,
			RunE: func(_ *cobra.Command, _ []string) error {
				dest := cert.ResolvePaths(opts.configPath)
				src := cert.ResolveUHTTPDPaths(cert.UHTTPDConfigPath)
				if err := cert.CopyFromUHTTPD(dest, src); err != nil {
					return err
				}
				logging.Infof("Controller TLS files saved to %s and %s.", dest.CertPath, dest.KeyPath)
				return nil
			},
		},
	)
}
