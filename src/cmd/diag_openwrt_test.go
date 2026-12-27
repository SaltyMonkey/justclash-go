package cmd

import "testing"

func TestOpenWrtDiagCommands(t *testing.T) {
	diag := newDiagCommand()
	for _, name := range []string{"orchestrator", "full", "nft", "routes", "hwid"} {
		cmd, rest, err := diag.Find([]string{name})
		if err != nil || cmd.Name() != name || len(rest) != 0 {
			t.Fatalf("diag %s was not registered correctly: %v", name, err)
		}
		flag := cmd.Flags().Lookup("unsafe")
		if name == "nft" || name == "full" {
			if flag == nil || flag.DefValue != "false" || flag.Value.Type() != "bool" {
				t.Fatalf("diag %s must require explicit --unsafe", name)
			}
		} else if flag != nil {
			t.Fatalf("unexpected --unsafe flag on diag %s", name)
		}
	}
}
