package dnsmasq

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	constants "github.com/SaltyMonkey/justclash-go/src/app/constants"
)

const (
	// DefaultSection is the primary dnsmasq UCI section managed by JustClash.
	DefaultSection = "dhcp.@dnsmasq[0]"
	// DefaultPackage is the OpenWrt UCI package containing dnsmasq settings.
	DefaultPackage = "dhcp"
	// DefaultInitdPath is the dnsmasq init script path.
	DefaultInitdPath = "/etc/init.d/dnsmasq"
	// DefaultDNSForwardMax matches dnsmasq.sh DNSMASQ_DNSFORWARDMAX.
	DefaultDNSForwardMax = 1200
	// DefaultPrefix matches the JustClash backup option prefix ($PROGNAME).
	DefaultPrefix = constants.ProgName
)

var (
	// ErrNotFound is returned by Runner.UCI when a requested UCI key does not exist.
	ErrNotFound = errors.New("uci entry not found")
	// ErrUnsupportedListFormat indicates a server list containing single quotes.
	ErrUnsupportedListFormat = errors.New("unsupported dnsmasq list format")
	// ErrUpstreamAlreadyActive indicates upstream is already configured without a JustClash backup.
	ErrUpstreamAlreadyActive = errors.New("dnsmasq already uses this upstream without an active " + constants.DisplayName + " backup")
	// ErrModifiedExternally indicates managed dnsmasq options changed outside JustClash; backup is preserved.
	ErrModifiedExternally = errors.New("dnsmasq settings changed outside " + constants.DisplayName + "; backup preserved")
)

// Options configures Update.
type Options struct {
	ApplyChanges  bool
	DNSListenPort int
	Prefix        string
	Section       string
	Package       string
}

func fillDefaults(opts Options) Options {
	opts.Prefix = cmp.Or(opts.Prefix, DefaultPrefix)
	opts.Section = cmp.Or(opts.Section, DefaultSection)
	opts.Package = cmp.Or(opts.Package, DefaultPackage)
	return opts
}

// DefaultServers returns deduplicated unscoped (default) DNS server entries,
// excluding domain-scoped dnsmasq zone rules like /example.com/1.1.1.1.
func DefaultServers(raw string) ([]string, error) {
	if strings.ContainsRune(raw, '\'') {
		return nil, ErrUnsupportedListFormat
	}
	var out []string
	for server := range strings.FieldsSeq(raw) {
		if isDomainScopedServer(server) {
			continue
		}
		if !slices.Contains(out, server) {
			out = append(out, server)
		}
	}
	return out, nil
}

// MergeServers combines original and current server lists, removing upstream and duplicates.
func MergeServers(original, current string, upstream string) ([]string, error) {
	if strings.ContainsRune(original, '\'') || strings.ContainsRune(current, '\'') {
		return nil, ErrUnsupportedListFormat
	}
	var merged []string
	for _, src := range [2]string{original, current} {
		for server := range strings.FieldsSeq(src) {
			if server == upstream || slices.Contains(merged, server) {
				continue
			}
			merged = append(merged, server)
		}
	}
	return merged, nil
}

func isDomainScopedServer(server string) bool {
	if !strings.HasPrefix(server, "/") {
		return false
	}
	rest := server[1:]
	lastSlash := strings.LastIndexByte(rest, '/')
	if lastSlash <= 0 {
		return false
	}
	selectors := rest[:lastSlash]
	for selector := range strings.SplitSeq(selectors, "/") {
		switch selector {
		case "#", "*", "*.":
			return false
		}
		if strings.HasPrefix(selector, ".") {
			if strings.TrimLeft(selector, ".") == "" {
				return false
			}
		}
	}
	return true
}

// Update redirects default dnsmasq upstream lookups to 127.0.0.1#<DNSListenPort>.
// When opts.ApplyChanges is false, it delegates to Restore on opts.Package.
// When a valid JustClash backup is already active, unchanged settings trigger zero restarts
// and port changes update upstream in a single restart without rewriting the original backup.
func Update(ctx context.Context, runner Runner, opts Options) error {
	if runner == nil {
		return errors.New("dnsmasq runner is nil")
	}
	opts = fillDefaults(opts)
	if !opts.ApplyChanges {
		return restorePackage(ctx, runner, opts.Package, opts.Prefix)
	}
	if opts.DNSListenPort < 1 || opts.DNSListenPort > 65535 {
		return fmt.Errorf("invalid dns listen port %d", opts.DNSListenPort)
	}

	showOut, err := runner.UCI(ctx, "-q", "-X", "show", opts.Section)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return fmt.Errorf("dnsmasq section %q not found", opts.Section)
		}
		return err
	}
	snap, err := parseUCIShow(opts.Package, showOut)
	if err != nil {
		return err
	}
	if len(snap.sections) != 1 {
		return fmt.Errorf("dnsmasq section %q not found", opts.Section)
	}
	section := snap.sections[0]
	upstream := fmt.Sprintf("127.0.0.1#%d", opts.DNSListenPort)

	// Fast path when this section already has an active JustClash backup.
	applied := snap.get(fmt.Sprintf("%s.%s_applied", section, opts.Prefix))
	if applied.present && applied.value == "1" {
		return updateActiveSection(ctx, runner, snap, section, opts, upstream)
	}
	if applied.present && applied.value != "" && applied.value != "0" {
		return fmt.Errorf("invalid %s.%s_applied value %q", section, opts.Prefix, applied.value)
	}

	// Clean up any stale applied backup on other dnsmasq sections before applying here.
	if err := restorePackage(ctx, runner, opts.Package, opts.Prefix); err != nil {
		return err
	}

	currentServers := snap.get(section + ".server")
	if slices.Contains(strings.Fields(currentServers.value), upstream) {
		return ErrUpstreamAlreadyActive
	}
	defaultServers, err := DefaultServers(currentServers.value)
	if err != nil {
		return err
	}

	bakTx := newUCITx(runner, opts.Package, snap)
	for _, opt := range []string{"server", "noresolv", "cachesize", "dnsforwardmax"} {
		val := snap.get(section + "." + opt)
		bakKey := fmt.Sprintf("%s.%s_%s", section, opts.Prefix, opt)
		presentKey := bakKey + "_present"
		if val.present {
			if err := bakTx.writeOption(bakKey, val.value, opt); err != nil {
				return err
			}
			bakTx.set(presentKey, "1")
		} else {
			bakTx.delete(bakKey)
			bakTx.set(presentKey, "0")
		}
	}

	// Mark applied before mutating live options so failed applies can still be rolled back.
	bakTx.set(fmt.Sprintf("%s.%s_applied_server", section, opts.Prefix), upstream)
	bakTx.set(fmt.Sprintf("%s.%s_applied", section, opts.Prefix), "1")
	if err := bakTx.commit(ctx); err != nil {
		return err
	}

	liveTx := newUCITx(runner, opts.Package, snap)
	liveTx.editServers(section+".server", defaultServers, []string{upstream})
	liveTx.set(section+".cachesize", "0")
	liveTx.set(section+".noresolv", "1")
	liveTx.set(section+".dnsforwardmax", fmt.Sprintf("%d", DefaultDNSForwardMax))
	if err := liveTx.commit(ctx); err != nil {
		return err
	}
	return runner.Restart(ctx)
}

func updateActiveSection(ctx context.Context, runner Runner, snap *uciSnapshot, section string, opts Options, newUpstream string) error {
	st, err := validateAppliedSection(snap, section, opts.Prefix)
	if err != nil {
		return err
	}

	curServers := st.cur["server"]
	hasNewUpstream := slices.Contains(strings.Fields(curServers.value), newUpstream)
	needServerEdit := st.upstream != newUpstream || !hasNewUpstream
	needOptionsEdit := false
	for _, opt := range st.options {
		if opt == "server" {
			continue
		}
		cur := st.cur[opt]
		if !cur.present || cur.value != expectedManagedValue(opt) {
			needOptionsEdit = true
			break
		}
	}
	if !needServerEdit && !needOptionsEdit {
		return nil
	}

	tx := newUCITx(runner, opts.Package, snap)
	// If port changed and newUpstream isn't already present, swap old -> new in one step.
	if needServerEdit {
		defaultServers, err := DefaultServers(curServers.value)
		if err != nil {
			return err
		}
		tx.editServers(section+".server", defaultServers, []string{newUpstream})
		tx.set(fmt.Sprintf("%s.%s_applied_server", section, opts.Prefix), newUpstream)
	}
	for _, opt := range st.options {
		if opt == "server" {
			continue
		}
		expected := expectedManagedValue(opt)
		cur := st.cur[opt]
		if !cur.present || cur.value != expected {
			tx.set(section+"."+opt, expected)
		}
	}
	if err := tx.commit(ctx); err != nil {
		return err
	}
	return runner.Restart(ctx)
}

type backupSnapshot struct {
	present  bool
	original string
}

type appliedSectionState struct {
	upstream       string
	options        []string
	snaps          map[string]backupSnapshot
	cur            map[string]optionalValue
	defaultServers []string
	mergedServers  []string
}

func validateAppliedSection(snap *uciSnapshot, section, prefix string) (*appliedSectionState, error) {
	upstreamVal := snap.get(fmt.Sprintf("%s.%s_applied_server", section, prefix))
	if !upstreamVal.present || upstreamVal.value == "" {
		return nil, fmt.Errorf("missing %s.%s_applied_server", section, prefix)
	}
	upstream := upstreamVal.value

	options := []string{"server", "noresolv", "cachesize"}
	if snap.get(fmt.Sprintf("%s.%s_dnsforwardmax_present", section, prefix)).present {
		options = append(options, "dnsforwardmax")
	}

	st := &appliedSectionState{
		upstream: upstream,
		options:  options,
		snaps:    make(map[string]backupSnapshot, len(options)),
		cur:      make(map[string]optionalValue, len(options)),
	}

	// Validate all managed options before modifying any of them.
	for _, opt := range options {
		bakKey := fmt.Sprintf("%s.%s_%s", section, prefix, opt)
		presentVal := snap.get(bakKey + "_present")
		if !presentVal.present {
			return nil, fmt.Errorf("missing backup presence flag %s_present", bakKey)
		}
		var orig string
		var origPresent bool
		switch presentVal.value {
		case "0":
			origPresent = false
		case "1":
			origPresent = true
			ov := snap.get(bakKey)
			if !ov.present {
				return nil, fmt.Errorf("missing backup value %s", bakKey)
			}
			orig = ov.value
		default:
			return nil, fmt.Errorf("invalid backup presence flag %s_present=%q", bakKey, presentVal.value)
		}
		st.snaps[opt] = backupSnapshot{present: origPresent, original: orig}

		cur := snap.get(section + "." + opt)
		st.cur[opt] = cur
		if opt == "server" {
			var err error
			st.defaultServers, err = DefaultServers(orig)
			if err != nil {
				return nil, err
			}
			st.mergedServers, err = MergeServers(strings.Join(st.defaultServers, " "), cur.value, upstream)
			if err != nil {
				return nil, err
			}
			continue
		}
		if cur.present == origPresent && cur.value == orig {
			continue
		}
		expected := expectedManagedValue(opt)
		if !cur.present || cur.value != expected {
			return nil, ErrModifiedExternally
		}
	}
	return st, nil
}

// Restore reverts every dnsmasq section marked with <prefix>_applied=1 after verifying
// managed options were not modified externally.
func Restore(ctx context.Context, runner Runner, prefix string) error {
	return restorePackage(ctx, runner, DefaultPackage, prefix)
}

func restorePackage(ctx context.Context, runner Runner, pkg, prefix string) error {
	if runner == nil {
		return errors.New("dnsmasq runner is nil")
	}
	pkg = cmp.Or(pkg, DefaultPackage)
	prefix = cmp.Or(prefix, DefaultPrefix)

	showOut, err := runner.UCI(ctx, "-q", "-X", "show", pkg)
	if err != nil {
		return err
	}
	snap, err := parseUCIShow(pkg, showOut)
	if err != nil {
		return err
	}

	for _, section := range snap.sections {
		applied := snap.get(fmt.Sprintf("%s.%s_applied", section, prefix))
		if !applied.present || applied.value == "" || applied.value == "0" {
			continue
		}
		if applied.value != "1" {
			return fmt.Errorf("invalid %s.%s_applied value %q", section, prefix, applied.value)
		}

		st, err := validateAppliedSection(snap, section, prefix)
		if err != nil {
			return err
		}

		liveTx := newUCITx(runner, pkg, snap)
		for _, opt := range st.options {
			orig := st.snaps[opt]
			if opt == "server" {
				if len(st.mergedServers) > 0 {
					// Preserve zone rules added or deleted while JustClash was running.
					liveTx.editServers(section+".server", []string{st.upstream}, st.defaultServers)
				} else if orig.present {
					if err := liveTx.writeOption(section+".server", "", "server"); err != nil {
						return err
					}
				} else {
					liveTx.delete(section + ".server")
				}
				continue
			}
			if orig.present {
				if err := liveTx.writeOption(section+"."+opt, orig.original, opt); err != nil {
					return err
				}
			} else {
				liveTx.delete(section + "." + opt)
			}
		}
		if err := liveTx.commit(ctx); err != nil {
			return err
		}
		if err := runner.Restart(ctx); err != nil {
			return err
		}

		// Keep the snapshot; the next apply overwrites it without backup-of-backups.
		flagTx := newUCITx(runner, pkg, snap)
		flagTx.set(fmt.Sprintf("%s.%s_applied", section, prefix), "0")
		if err := flagTx.commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

func expectedManagedValue(opt string) string {
	switch opt {
	case "noresolv":
		return "1"
	case "cachesize":
		return "0"
	case "dnsforwardmax":
		return fmt.Sprintf("%d", DefaultDNSForwardMax)
	default:
		return ""
	}
}
