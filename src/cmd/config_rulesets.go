package cmd

import (
	"fmt"
	"text/tabwriter"

	cobra "github.com/spf13/cobra"

	config "github.com/SaltyMonkey/justclash-go/src/app/config"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
)

func rulesetPaths(block bool) (builtInPath, userPath, label string) {
	if block {
		return paths.RulesetsBlocksFile, paths.UserRulesetsBlocksFile, "block ruleset"
	}
	return paths.RulesetsFile, paths.UserRulesetsFile, "ruleset"
}

func newConfigRulesetCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ruleset",
		Short: "List, add, or remove user routing and block rulesets",
	}

	var listBlock bool
	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List built-in and user rulesets (auth headers redacted)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			builtInPath, userPath, _ := rulesetPaths(listBlock)
			items, err := config.ListRulesets(builtInPath, userPath)
			if err != nil {
				return err
			}
			if len(items) == 0 {
				return nil
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "SOURCE\tID\tTYPE\tFORMAT\tNAME\tAUTH\tURL")
			for _, item := range items {
				auth := "-"
				if item.Entry.Auth != "" {
					auth = "set"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
					item.Source,
					item.Entry.ID,
					item.Entry.Type,
					item.Entry.Format,
					item.Entry.Name,
					auth,
					item.Entry.URL,
				)
			}
			return tw.Flush()
		},
	}
	listCmd.Flags().BoolVar(&listBlock, "block", false, "Operate on block rulesets instead of routing rulesets")

	var (
		addBlock bool
		addID    string
		addName  string
		addType  string
		addURL   string
		addAuth  string
	)
	addCmd := &cobra.Command{
		Use:     "add",
		Short:   "Add a custom user ruleset entry (atomic write, mode 0600)",
		Example: commandExamples("config ruleset add --id my-sites --name 'My sites' --type domain --url 'https://example.com/list.mrs'"),
		Args:    cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			builtInPath, userPath, label := rulesetPaths(addBlock)
			saved, err := config.AddUserRuleset(builtInPath, userPath, config.RulesetEntry{
				ID:   addID,
				Name: addName,
				Type: addType,
				URL:  addURL,
				Auth: addAuth,
			})
			if err != nil {
				return err
			}
			logging.Infof("Added %s %q (%s, %s).", label, saved.ID, saved.Type, saved.Format)
			return nil
		},
	}
	addCmd.Flags().BoolVar(&addBlock, "block", false, "Add to user.block.rulesets.json instead of user.rulesets.json")
	addCmd.Flags().StringVar(&addID, "id", "", "Unique ruleset identifier (1-64 ASCII letters, digits, _, -)")
	addCmd.Flags().StringVar(&addName, "name", "", "Human-readable ruleset name")
	addCmd.Flags().StringVar(&addType, "type", "domain", "Ruleset type (domain or ipcidr)")
	addCmd.Flags().StringVar(&addURL, "url", "", "HTTPS URL or absolute local file path")
	addCmd.Flags().StringVar(&addAuth, "auth", "", "Optional Authorization header value")
	_ = addCmd.MarkFlagRequired("id")
	_ = addCmd.MarkFlagRequired("name")
	_ = addCmd.MarkFlagRequired("url")

	var removeBlock bool
	removeCmd := &cobra.Command{
		Use:   "remove <id>",
		Short: "Remove a custom user ruleset entry by ID",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			_, userPath, label := rulesetPaths(removeBlock)
			if err := config.RemoveUserRuleset(userPath, args[0]); err != nil {
				return err
			}
			logging.Infof("Removed %s %q.", label, args[0])
			return nil
		},
	}
	removeCmd.Flags().BoolVar(&removeBlock, "block", false, "Remove from user.block.rulesets.json instead of user.rulesets.json")

	cmd.AddCommand(listCmd, addCmd, removeCmd)
	return cmd
}
