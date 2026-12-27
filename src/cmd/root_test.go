package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cobra "github.com/spf13/cobra"
)

func TestCommandTreeHygiene(t *testing.T) {
	var out bytes.Buffer
	root := NewRootCommand()
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"help"})

	if err := root.Execute(); err != nil {
		t.Fatalf("root help failed: %v", err)
	}

	helpText := out.String()
	for _, group := range []string{
		"Service Management:",
		"Live Control (requires running orchestrator):",
		"Configuration:",
		"Resources:",
		"Diagnostics & Logs:",
	} {
		if !strings.Contains(helpText, group) {
			t.Errorf("help output missing group %q:\n%s", group, helpText)
		}
	}
	if strings.Contains(helpText, "completion") {
		t.Errorf("completion command leaked into help output:\n%s", helpText)
	}
	if strings.Contains(helpText, "\n  debug ") {
		t.Errorf("hidden debug command leaked into help output:\n%s", helpText)
	}

	validGroups := make(map[string]bool, len(root.Groups()))
	for _, g := range root.Groups() {
		validGroups[g.ID] = true
	}
	for _, c := range root.Commands() {
		if c.Hidden || c.Name() == "help" {
			continue
		}
		if !validGroups[c.GroupID] {
			t.Errorf("top-level command %q has invalid GroupID %q", c.Name(), c.GroupID)
		}
	}

	if debugCmd, _, err := root.Find([]string{"debug"}); err != nil || !debugCmd.Hidden {
		t.Errorf("debug command should exist and be hidden (err=%v)", err)
	}
	if resolved, _, err := root.Find([]string{"logs", "system"}); err != nil || resolved.Name() != "service" {
		t.Errorf("logs system should resolve to service alias (resolved=%v, err=%v)", resolved, err)
	}

	var walk func(*cobra.Command)
	walk = func(parent *cobra.Command) {
		seen := make(map[string]string)
		for _, c := range parent.Commands() {
			if strings.TrimSpace(c.Use) == "" {
				t.Errorf("command under %q has empty Use", parent.CommandPath())
			}
			if !c.Hidden && strings.TrimSpace(c.Short) == "" {
				t.Errorf("command %q has empty Short", c.CommandPath())
			}
			for _, token := range append([]string{c.Name()}, c.Aliases...) {
				if prev, dup := seen[token]; dup {
					t.Errorf("duplicate command/alias %q under %q (%q and %q)", token, parent.CommandPath(), prev, c.Name())
				}
				seen[token] = c.Name()
			}
			walk(c)
		}
	}
	walk(root)
}

func TestGlobalConfigFlag(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "justclash")
	want := "config main 'settings'\n\toption ipv6_enabled '0'\n"
	if err := os.WriteFile(cfgPath, []byte(want), 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	root := NewRootCommand()
	root.SetOut(&out)
	root.SetArgs([]string{"config", "show", "service", "--unsafe", "--config", cfgPath})

	if err := root.Execute(); err != nil {
		t.Fatalf("config show service --config failed: %v", err)
	}
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}
