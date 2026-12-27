package cmd

import (
	"slices"
	"testing"
)

func TestConfigListFlags(t *testing.T) {
	routeFlags := []string{"domain", "ruleset", "dest-ip", "src-ip", "tcp-port", "udp-port", "geosite", "geoip"}
	for _, tc := range []struct {
		target, action string
		flags          []string
	}{
		{"route", "add", routeFlags},
		{"route", "remove", routeFlags},
		{"group", "add", []string{"proxy", "provider"}},
		{"group", "set", []string{"add-proxy", "remove-proxy", "add-provider", "remove-provider"}},
	} {
		t.Run(tc.target+"/"+tc.action, func(t *testing.T) {
			cmd, _, err := newConfigCommand(&cliOptions{}).Find([]string{tc.target, tc.action})
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range tc.flags {
				flag := "--" + name
				if err := cmd.ParseFlags([]string{flag, "A,B", flag, "C", flag, `"D,E"`}); err != nil {
					t.Fatal(err)
				}
				got, err := cmd.Flags().GetStringSlice(name)
				if err != nil {
					t.Fatal(err)
				}
				if !slices.Equal(got, []string{"A", "B", "C", "D,E"}) {
					t.Errorf("%s parsed as %q", flag, got)
				}
			}
		})
	}
}

func TestConfigListFlagsRejectMalformedCSV(t *testing.T) {
	cmd, _, err := newConfigCommand(&cliOptions{}).Find([]string{"group", "add"})
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.ParseFlags([]string{"--proxy", `"A,B`}); err == nil {
		t.Fatal("expected an error for an unterminated CSV field")
	}
}

func TestConfigInboundAuthFlagsKeepCommas(t *testing.T) {
	for _, name := range []string{"auth", "add-auth", "remove-auth"} {
		action := "set"
		if name == "auth" {
			action = "add"
		}
		cmd, _, err := newConfigCommand(&cliOptions{}).Find([]string{"inbound", action})
		if err != nil {
			t.Fatal(err)
		}
		flag := "--" + name
		if err := cmd.ParseFlags([]string{flag, "A,B", flag, "C"}); err != nil {
			t.Fatal(err)
		}
		got, err := cmd.Flags().GetStringArray(name)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, []string{"A,B", "C"}) {
			t.Errorf("%s must keep each argument intact", flag)
		}
	}
}
