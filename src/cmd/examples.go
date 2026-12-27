package cmd

import (
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants"
)

// commandExamples prefixes each Cobra example with the installed command name.
func commandExamples(commands ...string) string {
	if len(commands) == 0 {
		return ""
	}
	const prefix = "  " + constants.ProgName + " "
	return prefix + strings.Join(commands, "\n"+prefix)
}
