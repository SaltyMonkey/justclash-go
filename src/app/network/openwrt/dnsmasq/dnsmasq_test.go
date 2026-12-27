package dnsmasq

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

type fakeRunner struct {
	data     map[string]string
	sections map[string]string // e.g. "dhcp.cfg01411c" -> "dnsmasq"
	aliases  map[string]string // e.g. "dhcp.@dnsmasq[0]" -> "dhcp.cfg01411c"
	restarts int
	commits  int
	reverts  int
	batches  int
	failOn   string
	ops      []string
}

func newFakeRunner() *fakeRunner {
	return &fakeRunner{
		data:     make(map[string]string),
		sections: map[string]string{"dhcp.cfg01411c": "dnsmasq"},
		aliases:  map[string]string{"dhcp.@dnsmasq[0]": "dhcp.cfg01411c"},
	}
}

func (f *fakeRunner) resolveKey(key string) string {
	for alias, real := range f.aliases {
		if key == alias || strings.HasPrefix(key, alias+".") {
			return real + strings.TrimPrefix(key, alias)
		}
	}
	return key
}

func (f *fakeRunner) UCI(_ context.Context, args ...string) (string, error) {
	// Strip leading flags (-q, -X).
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		args = args[1:]
	}
	if len(args) == 0 {
		return "", errors.New("empty uci args")
	}
	switch args[0] {
	case "show":
		target := args[1]
		resolved := f.resolveKey(target)
		var lines []string
		if typ, ok := f.sections[resolved]; ok {
			lines = append(lines, fmt.Sprintf("%s=%s", resolved, typ))
			prefix := resolved + "."
			for k, v := range f.data {
				if strings.HasPrefix(k, prefix) {
					lines = append(lines, formatFakeShowOption(k, v))
				}
			}
			return strings.Join(lines, "\n"), nil
		}
		if strings.ContainsRune(resolved, '.') {
			return "", ErrNotFound
		}
		pkgPrefix := resolved + "."
		for sec, typ := range f.sections {
			if strings.HasPrefix(sec, pkgPrefix) {
				lines = append(lines, fmt.Sprintf("%s=%s", sec, typ))
				secPrefix := sec + "."
				for k, v := range f.data {
					if strings.HasPrefix(k, secPrefix) {
						lines = append(lines, formatFakeShowOption(k, v))
					}
				}
			}
		}
		return strings.Join(lines, "\n"), nil
	case "get":
		key := f.resolveKey(args[1])
		if typ, ok := f.sections[key]; ok {
			return typ, nil
		}
		val, ok := f.data[key]
		if !ok {
			return "", ErrNotFound
		}
		return val, nil
	case "set":
		key, val, ok := strings.Cut(args[1], "=")
		if !ok {
			return "", fmt.Errorf("bad set arg %q", args[1])
		}
		f.data[f.resolveKey(key)] = val
		return "", nil
	case "delete":
		delete(f.data, f.resolveKey(args[1]))
		return "", nil
	case "add_list":
		key, val, ok := strings.Cut(args[1], "=")
		if !ok {
			return "", fmt.Errorf("bad add_list arg %q", args[1])
		}
		rk := f.resolveKey(key)
		cur := strings.Fields(f.data[rk])
		if val != "" {
			cur = append(cur, val)
		}
		f.data[rk] = strings.Join(cur, " ")
		return "", nil
	case "del_list":
		key, val, ok := strings.Cut(args[1], "=")
		if !ok {
			return "", fmt.Errorf("bad del_list arg %q", args[1])
		}
		rk := f.resolveKey(key)
		cur := strings.Fields(f.data[rk])
		cur = slices.DeleteFunc(cur, func(s string) bool { return s == val })
		if len(cur) == 0 {
			delete(f.data, rk)
		} else {
			f.data[rk] = strings.Join(cur, " ")
		}
		return "", nil
	case "commit":
		f.commits++
		return "", nil
	case "revert":
		f.reverts++
		return "", nil
	default:
		return "", fmt.Errorf("unsupported uci op %q", args[0])
	}
}

func formatFakeShowOption(key, val string) string {
	if strings.HasSuffix(key, ".server") || strings.HasSuffix(key, "_server") {
		items := strings.Fields(val)
		if len(items) == 0 {
			return fmt.Sprintf("%s=''", key)
		}
		for i, item := range items {
			items[i] = "'" + strings.ReplaceAll(item, "'", `'\''`) + "'"
		}
		return key + "=" + strings.Join(items, " ")
	}
	return fmt.Sprintf("%s='%s'", key, strings.ReplaceAll(val, "'", `'\''`))
}

type batchFakeRunner struct {
	*fakeRunner
}

func (b *batchFakeRunner) Batch(ctx context.Context, cmds [][]string) error {
	b.batches++
	for _, cmd := range cmds {
		if cmd[0] == "commit" {
			return errors.New("commit must not run inside uci batch")
		}
		b.ops = append(b.ops, cmd[0])
		if b.failOn != "" && strings.Contains(strings.Join(cmd, " "), b.failOn) {
			return errors.New("injected batch failure")
		}
		if _, err := b.UCI(ctx, cmd...); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeRunner) Restart(_ context.Context) error {
	f.restarts++
	return nil
}

func TestDefaultServersAndMerge(t *testing.T) {
	got, err := DefaultServers("1.1.1.1 /example.com/10.0.0.1 /a.test/b.test/10.0.0.2 /#/8.8.8.8 /*/8.8.4.4 /.../9.9.9.9 1.1.1.1")
	if err != nil {
		t.Fatalf("DefaultServers failed: %v", err)
	}
	want := []string{"1.1.1.1", "/#/8.8.8.8", "/*/8.8.4.4", "/.../9.9.9.9"}
	if !slices.Equal(got, want) {
		t.Fatalf("DefaultServers() = %v, want %v", got, want)
	}
	if _, err := DefaultServers("'1.1.1.1'"); !errors.Is(err, ErrUnsupportedListFormat) {
		t.Fatalf("expected ErrUnsupportedListFormat, got %v", err)
	}

	merged, err := MergeServers("1.1.1.1 8.8.8.8", "127.0.0.1#7894 /corp.local/10.0.0.5 1.1.1.1", "127.0.0.1#7894")
	if err != nil {
		t.Fatalf("MergeServers failed: %v", err)
	}
	wantMerged := []string{"1.1.1.1", "8.8.8.8", "/corp.local/10.0.0.5"}
	if !slices.Equal(merged, wantMerged) {
		t.Fatalf("MergeServers() = %v, want %v", merged, wantMerged)
	}
}

func TestUpdateAndRestoreRoundTripPreservesZoneRules(t *testing.T) {
	r := newFakeRunner()
	r.data["dhcp.cfg01411c.server"] = "1.1.1.1 /old.local/10.0.0.1 /keep.local/10.0.0.2"
	r.data["dhcp.cfg01411c.cachesize"] = "1500"

	err := Update(context.Background(), r, Options{
		ApplyChanges:  true,
		DNSListenPort: 7894,
	})
	if err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if r.restarts != 1 {
		t.Fatalf("expected 1 restart, got %d", r.restarts)
	}
	if got := r.data["dhcp.cfg01411c.server"]; got != "/old.local/10.0.0.1 /keep.local/10.0.0.2 127.0.0.1#7894" {
		t.Fatalf("unexpected updated servers: %q", got)
	}
	if r.data["dhcp.cfg01411c.cachesize"] != "0" || r.data["dhcp.cfg01411c.noresolv"] != "1" || r.data["dhcp.cfg01411c.dnsforwardmax"] != "1200" {
		t.Fatalf("unexpected managed options: %+v", r.data)
	}

	// Simulate user deleting /old.local and adding /new.local while running.
	r.data["dhcp.cfg01411c.server"] = "/keep.local/10.0.0.2 /new.local/10.0.0.3 127.0.0.1#7894"

	if err := Restore(context.Background(), r, DefaultPrefix); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if r.restarts != 2 {
		t.Fatalf("expected 2 restarts, got %d", r.restarts)
	}
	if got := r.data["dhcp.cfg01411c.server"]; got != "/keep.local/10.0.0.2 /new.local/10.0.0.3 1.1.1.1" {
		t.Fatalf("unexpected restored servers: %q", got)
	}
	if r.data["dhcp.cfg01411c.cachesize"] != "1500" {
		t.Fatalf("expected cachesize restored to 1500, got %q", r.data["dhcp.cfg01411c.cachesize"])
	}
	if _, exists := r.data["dhcp.cfg01411c.noresolv"]; exists {
		t.Fatal("expected initially absent noresolv to be deleted on restore")
	}
	if _, exists := r.data["dhcp.cfg01411c.dnsforwardmax"]; exists {
		t.Fatal("expected initially absent dnsforwardmax to be deleted on restore")
	}
	if r.data["dhcp.cfg01411c.justclash_applied"] != "0" {
		t.Fatalf("expected applied flag reset to 0, got %q", r.data["dhcp.cfg01411c.justclash_applied"])
	}
}

func TestUpdateDisabledRestoresExistingBackup(t *testing.T) {
	r := newFakeRunner()
	r.data["dhcp.cfg01411c.noresolv"] = "0"
	if err := Update(context.Background(), r, Options{ApplyChanges: true, DNSListenPort: 7894}); err != nil {
		t.Fatal(err)
	}
	if err := Update(context.Background(), r, Options{ApplyChanges: false, DNSListenPort: 7894}); err != nil {
		t.Fatal(err)
	}
	if r.data["dhcp.cfg01411c.noresolv"] != "0" || r.data["dhcp.cfg01411c.justclash_applied"] != "0" {
		t.Fatalf("expected backup restored when ApplyChanges=false, got %+v", r.data)
	}
}

func TestUpdateRejectsPreExistingUpstream(t *testing.T) {
	r := newFakeRunner()
	r.data["dhcp.cfg01411c.server"] = "127.0.0.1#7894"
	err := Update(context.Background(), r, Options{ApplyChanges: true, DNSListenPort: 7894})
	if !errors.Is(err, ErrUpstreamAlreadyActive) {
		t.Fatalf("expected ErrUpstreamAlreadyActive, got %v", err)
	}
}

func TestRestoreDetectsExternalModification(t *testing.T) {
	r := newFakeRunner()
	r.data["dhcp.cfg01411c.cachesize"] = "500"
	if err := Update(context.Background(), r, Options{ApplyChanges: true, DNSListenPort: 7894}); err != nil {
		t.Fatal(err)
	}
	restartsBefore := r.restarts
	r.data["dhcp.cfg01411c.cachesize"] = "999"

	err := Restore(context.Background(), r, DefaultPrefix)
	if !errors.Is(err, ErrModifiedExternally) {
		t.Fatalf("expected ErrModifiedExternally, got %v", err)
	}
	if r.restarts != restartsBefore {
		t.Fatal("expected no dnsmasq restart when external edit detected")
	}
	if r.data["dhcp.cfg01411c.justclash_applied"] != "1" {
		t.Fatal("expected backup flag preserved when external edit detected")
	}
}

func TestRestoreLegacyBackupWithoutDNSForwardMaxFlag(t *testing.T) {
	r := newFakeRunner()
	r.data["dhcp.cfg01411c.server"] = "127.0.0.1#7894"
	r.data["dhcp.cfg01411c.noresolv"] = "1"
	r.data["dhcp.cfg01411c.cachesize"] = "0"
	r.data["dhcp.cfg01411c.dnsforwardmax"] = "2048"
	r.data["dhcp.cfg01411c.justclash_applied"] = "1"
	r.data["dhcp.cfg01411c.justclash_applied_server"] = "127.0.0.1#7894"
	r.data["dhcp.cfg01411c.justclash_server_present"] = "1"
	r.data["dhcp.cfg01411c.justclash_server"] = "8.8.8.8"
	r.data["dhcp.cfg01411c.justclash_noresolv_present"] = "0"
	r.data["dhcp.cfg01411c.justclash_cachesize_present"] = "0"

	if err := Restore(context.Background(), r, DefaultPrefix); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if r.data["dhcp.cfg01411c.dnsforwardmax"] != "2048" {
		t.Fatalf("expected legacy restore to leave dnsforwardmax untouched, got %q", r.data["dhcp.cfg01411c.dnsforwardmax"])
	}
	if r.data["dhcp.cfg01411c.server"] != "8.8.8.8" {
		t.Fatalf("expected server restored to 8.8.8.8, got %q", r.data["dhcp.cfg01411c.server"])
	}
}

func TestUpdateSamePortSkipsRestartAndPortChangeUsesSingleRestart(t *testing.T) {
	r := newFakeRunner()
	r.data["dhcp.cfg01411c.server"] = "1.1.1.1 /corp.local/10.0.0.1"
	r.data["dhcp.cfg01411c.cachesize"] = "1000"

	if err := Update(context.Background(), r, Options{ApplyChanges: true, DNSListenPort: 7894}); err != nil {
		t.Fatal(err)
	}
	if r.restarts != 1 {
		t.Fatalf("expected 1 restart on initial apply, got %d", r.restarts)
	}

	// Same port & valid managed options -> 0 restarts.
	if err := Update(context.Background(), r, Options{ApplyChanges: true, DNSListenPort: 7894}); err != nil {
		t.Fatalf("idempotent Update failed: %v", err)
	}
	if r.restarts != 1 {
		t.Fatalf("expected 0 extra restarts on unchanged port, got %d", r.restarts)
	}

	// Port change -> 1 restart (not 2), original backup preserved.
	if err := Update(context.Background(), r, Options{ApplyChanges: true, DNSListenPort: 1053}); err != nil {
		t.Fatalf("port-change Update failed: %v", err)
	}
	if r.restarts != 2 {
		t.Fatalf("expected 1 restart on port change (total 2), got %d", r.restarts)
	}
	if got := r.data["dhcp.cfg01411c.server"]; got != "/corp.local/10.0.0.1 127.0.0.1#1053" {
		t.Fatalf("unexpected updated server list: %q", got)
	}
	if got := r.data["dhcp.cfg01411c.justclash_server"]; got != "1.1.1.1 /corp.local/10.0.0.1" {
		t.Fatalf("expected original server backup preserved, got %q", got)
	}
	if err := Restore(context.Background(), r, DefaultPrefix); err != nil {
		t.Fatalf("Restore after port change failed: %v", err)
	}
	if got := r.data["dhcp.cfg01411c.server"]; got != "/corp.local/10.0.0.1 1.1.1.1" {
		t.Fatalf("unexpected restored server list: %q", got)
	}
}

func TestParseUCIShowAndBatchQuoting(t *testing.T) {
	raw := strings.Join([]string{
		"dhcp.cfg01411c=dnsmasq",
		"dhcp.cfg01411c.server='1.1.1.1' '/corp.local/10.0.0.1'",
		"dhcp.cfg01411c.cachesize='1500'",
		"dhcp.cfg01411c.empty=''",
		"dhcp.cfg01411c.note='hello world'",
		"dhcp.cfg01411c.quote='a'\\''b'",
		"custom.other=dnsmasq",
		"",
	}, "\n")
	snap, err := parseUCIShow("dhcp", raw)
	if err != nil {
		t.Fatalf("parseUCIShow failed: %v", err)
	}
	if !slices.Equal(snap.sections, []string{"dhcp.cfg01411c"}) {
		t.Fatalf("sections = %v", snap.sections)
	}
	if got := snap.get("dhcp.cfg01411c.server"); !got.present || got.value != "1.1.1.1 /corp.local/10.0.0.1" {
		t.Fatalf("server = %+v", got)
	}
	if got := snap.get("dhcp.cfg01411c.empty"); !got.present || got.value != "" {
		t.Fatalf("empty = %+v", got)
	}
	if got := snap.get("dhcp.cfg01411c.note"); !got.present || got.value != "hello world" {
		t.Fatalf("note = %+v", got)
	}
	if got := snap.get("dhcp.cfg01411c.quote"); !got.present || got.value != "a'b" {
		t.Fatalf("quote = %+v", got)
	}

	script, err := formatUCIBatch([][]string{
		{"set", "dhcp.cfg01411c.note=a'b c"},
		{"add_list", "dhcp.cfg01411c.server=127.0.0.1#7894"},
		{"commit", "dhcp"},
	})
	if err != nil {
		t.Fatalf("formatUCIBatch failed: %v", err)
	}
	want := "set dhcp.cfg01411c.note='a'\\''b c'\nadd_list dhcp.cfg01411c.server='127.0.0.1#7894'\ncommit dhcp\n"
	if script != want {
		t.Fatalf("formatUCIBatch = %q, want %q", script, want)
	}
	if _, err := formatUCIBatch([][]string{{"set", "dhcp.a=bad\nline"}}); err == nil {
		t.Fatal("expected control character error")
	}
}

func TestParseUCIShowHandlesMultilineAndIgnoresOtherSections(t *testing.T) {
	raw := strings.Join([]string{
		"dhcp.host1=host",
		"dhcp.host1.note='line1\ndhcp.cfg02ffff=dnsmasq\ndhcp.cfg01411c.cachesize='\\''999'\\''\nline4'",
		"dhcp.host1.broken='unterminated",
	}, "\n")
	if _, err := parseUCIShow("dhcp", raw); err != nil {
		t.Fatalf("expected broken unrelated section to be ignored, got %v", err)
	}

	valid := strings.Join([]string{
		"dhcp.host1=host",
		"dhcp.host1.note='line1\ndhcp.cfg02ffff=dnsmasq\ndhcp.cfg01411c.cachesize='\\''999'\\''\nline4'",
		"dhcp.host1.name='laptop'",
		"dhcp.cfg01411c=dnsmasq",
		"dhcp.cfg01411c.comment='a\nb'",
		"dhcp.cfg01411c.cachesize='1500'",
		"other.sec.note='x\ndhcp.cfg03aaaa=dnsmasq'",
		"",
	}, "\n")
	snap, err := parseUCIShow("dhcp", valid)
	if err != nil {
		t.Fatalf("parseUCIShow failed on multiline values: %v", err)
	}
	if !slices.Equal(snap.sections, []string{"dhcp.cfg01411c"}) {
		t.Fatalf("unexpected sections: %v", snap.sections)
	}
	if got := snap.get("dhcp.cfg01411c.cachesize"); !got.present || got.value != "1500" {
		t.Fatalf("cachesize = %+v, want 1500", got)
	}
	if got := snap.get("dhcp.cfg01411c.comment"); !got.present || got.value != "a\nb" {
		t.Fatalf("comment = %+v", got)
	}
	if got := snap.get("dhcp.host1.name"); got.present {
		t.Fatalf("expected unrelated section option to be skipped, got %+v", got)
	}

	badDnsmasq := "dhcp.cfg01411c=dnsmasq\ndhcp.cfg01411c.cachesize='1500\n"
	if _, err := parseUCIShow("dhcp", badDnsmasq); err == nil {
		t.Fatal("expected unterminated single quote error for dnsmasq section")
	}
}

type cancelCheckingRunner struct {
	*fakeRunner
	cancel      context.CancelFunc
	revertCalls int
	revertErr   error
}

func (c *cancelCheckingRunner) UCI(ctx context.Context, args ...string) (string, error) {
	if slices.Contains(args, "revert") {
		c.revertCalls++
		c.revertErr = ctx.Err()
		return "", ctx.Err()
	}
	return c.fakeRunner.UCI(ctx, args...)
}

func (c *cancelCheckingRunner) Batch(_ context.Context, _ [][]string) error {
	c.cancel()
	return context.Canceled
}

func TestTxRevertDetachesCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := &cancelCheckingRunner{
		fakeRunner: newFakeRunner(),
		cancel:     cancel,
	}
	snap := &uciSnapshot{values: make(map[string]optionalValue)}
	tx := newUCITx(r, "dhcp", snap)
	tx.set("dhcp.cfg01411c.noresolv", "1")
	if err := tx.commit(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if r.revertCalls != 1 {
		t.Fatalf("expected 1 revert call, got %d", r.revertCalls)
	}
	if r.revertErr != nil {
		t.Fatalf("expected revert to run with uncanceled context, got %v", r.revertErr)
	}
}

func TestBatchUpdateEmptyScalarAndRevertOnError(t *testing.T) {
	base := newFakeRunner()
	base.data["dhcp.cfg01411c.cachesize"] = ""
	r := &batchFakeRunner{fakeRunner: base}

	if err := Update(context.Background(), r, Options{ApplyChanges: true, DNSListenPort: 7894}); err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if r.batches != 2 {
		t.Fatalf("expected 2 batches (backup + live), got %d", r.batches)
	}
	if got := r.data["dhcp.cfg01411c.justclash_cachesize"]; got != "" {
		t.Fatalf("expected empty scalar backup preserved, got %q", got)
	}
	// Idempotent update uses 0 batches.
	if err := Update(context.Background(), r, Options{ApplyChanges: true, DNSListenPort: 7894}); err != nil {
		t.Fatalf("idempotent Update failed: %v", err)
	}
	if r.batches != 2 {
		t.Fatalf("expected 0 batches on idempotent Update, got %d", r.batches)
	}

	// Failure inside batch must call uci revert.
	base2 := newFakeRunner()
	r2 := &batchFakeRunner{fakeRunner: base2}
	r2.failOn = "noresolv=1"
	if err := Update(context.Background(), r2, Options{ApplyChanges: true, DNSListenPort: 7894}); err == nil {
		t.Fatal("expected injected batch failure")
	}
	if r2.reverts != 1 {
		t.Fatalf("expected 1 revert on failed batch, got %d", r2.reverts)
	}
}

func TestUpdateUsesCustomPackageForRestore(t *testing.T) {
	r := &fakeRunner{
		data: map[string]string{
			"custom.main.noresolv":                "0",
			"custom.main.cachesize":               "0",
			"custom.main.justclash_applied":       "1",
			"custom.main.justclash_applied_server": "127.0.0.1#7894",
			"custom.main.justclash_server_present": "0",
			"custom.main.justclash_noresolv_present": "1",
			"custom.main.justclash_noresolv":      "0",
			"custom.main.justclash_cachesize_present": "0",
			"custom.main.server":                  "127.0.0.1#7894",
		},
		sections: map[string]string{"custom.main": "dnsmasq"},
		aliases:  map[string]string{},
	}
	if err := Update(context.Background(), r, Options{ApplyChanges: false, Package: "custom", Section: "custom.main"}); err != nil {
		t.Fatalf("custom package Restore failed: %v", err)
	}
	if r.data["custom.main.justclash_applied"] != "0" {
		t.Fatalf("expected custom package applied flag reset, got %q", r.data["custom.main.justclash_applied"])
	}
}
