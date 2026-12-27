package openwrt

import (
	"context"
	"os"
	"path/filepath"
	"time"

	nftables "github.com/SaltyMonkey/justclash-go/src/app/network/openwrt/nftables"
	rulesets "github.com/SaltyMonkey/justclash-go/src/app/network/rulesets"
)

type rulesetFileStamp struct {
	exists  bool
	size    int64
	modTime time.Time
}

func snapshotRulesetStamps(rulesWorkdir string, refs []rulesets.Ref) map[string]rulesetFileStamp {
	stamps := make(map[string]rulesetFileStamp, len(refs))
	for _, ref := range refs {
		filePath := rulesets.FilePath(ref, rulesWorkdir)
		if info, err := os.Stat(filePath); err == nil && !info.IsDir() {
			stamps[ref.Name] = rulesetFileStamp{exists: true, size: info.Size(), modTime: info.ModTime()}
		}
	}
	return stamps
}

func (m *Manager) updateRuleset(ctx context.Context, tableName string, ref rulesets.Ref, filePath string, ipv6Enabled bool) {
	safeName := nftables.SanitizeSetName(ref.Name)
	if err := nftables.PopulateRulesetFile(ctx, tableName, safeName, filePath, ipv6Enabled); err != nil {
		m.log.Errorf("Ruleset update %s from %s failed: %v", ref.Name, filepath.Base(filePath), err)
		return
	}
	m.log.Infof("Updated nftables set ruleset_%s from %s", safeName, filepath.Base(filePath))
}

func (m *Manager) syncChangedRulesets(ctx context.Context, nft *nftables.Config, before map[string]rulesetFileStamp) {
	for _, ref := range nft.Rulesets {
		filePath := rulesets.FilePath(ref, nft.RulesWorkdirPath)
		info, err := os.Stat(filePath)
		if err != nil || info.IsDir() || info.Size() == 0 {
			continue
		}
		prev := before[ref.Name]
		if prev.exists && prev.size == info.Size() && prev.modTime.Equal(info.ModTime()) {
			continue
		}
		m.updateRuleset(ctx, nft.TableName, ref, filePath, nft.IPv6Enabled)
	}
}
