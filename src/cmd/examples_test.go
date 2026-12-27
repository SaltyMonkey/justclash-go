package cmd

import (
	"testing"

	"github.com/SaltyMonkey/justclash-go/src/app/constants"
)

func TestCommandExamples(t *testing.T) {
	const prefix = "  " + constants.ProgName + " "
	for _, tc := range []struct {
		commands []string
		want     string
	}{
		{nil, ""},
		{[]string{"reload"}, prefix + "reload"},
		{[]string{"config backup", "config restore"}, prefix + "config backup\n" + prefix + "config restore"},
	} {
		if got := commandExamples(tc.commands...); got != tc.want {
			t.Errorf("commandExamples = %q, want %q", got, tc.want)
		}
	}
}
