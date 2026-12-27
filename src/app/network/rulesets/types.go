// Package rulesets reads and watches IP-CIDR lists shared by network backends.
package rulesets

import "path/filepath"

// Ref identifies an active IP-CIDR ruleset.
type Ref struct {
	Name   string
	Source string
}

// FilePath resolves the local file path corresponding to ref.
func FilePath(ref Ref, workdirRulesPath string) string {
	if filepath.IsAbs(ref.Source) {
		return ref.Source
	}
	return filepath.Join(workdirRulesPath, ref.Name+".list")
}
