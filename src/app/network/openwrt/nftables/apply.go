package nftables

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	rulesets "github.com/SaltyMonkey/justclash-go/src/app/network/rulesets"
	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
	process "github.com/SaltyMonkey/justclash-go/src/internal/process"
)

const nftBin = "nft"

type preparedInputs struct {
	tableName      string
	fakeIP4        []netip.Prefix
	fakeIP6        []netip.Prefix
	privateIP4     []netip.Prefix
	privateIP6     []netip.Prefix
	staticIP4      []netip.Prefix
	staticIP6      []netip.Prefix
	sourceIP4      []netip.Prefix
	sourceIP6      []netip.Prefix
	dohIP4         []netip.Prefix
	dohIP6         []netip.Prefix
	excludedIP4    []netip.Prefix
	excludedIP6    []netip.Prefix
	excludedMACs   []net.HardwareAddr
	excludedPorts  []uint16
	routerPorts    []uint16
	excludedUIDs   []uint32
	inputIfaces    []string
	dnsRedirIfaces []string
	rulesets       []preparedRuleset
	warnings       []string
}

type preparedRuleset struct {
	safeName string
	filePath string
}

type nftTablesJSON struct {
	NFTables []struct {
		Table *struct {
			Family string `json:"family"`
			Name   string `json:"name"`
		} `json:"table"`
	} `json:"nftables"`
}

// TableExists reports whether the named inet nftables table currently exists in the kernel.
func TableExists(ctx context.Context, tableName string) (bool, error) {
	tableName, err := normalizeTableName(tableName)
	if err != nil {
		return false, err
	}
	res, err := process.Run(ctx, process.RunSpec{
		Path:    nftBin,
		Args:    []string{"-j", "list", "tables"},
		Timeout: policy.NFTCommandTimeout,
	})
	if err != nil {
		return false, fmt.Errorf("list nftables tables: %w", err)
	}
	parsed, err := jsonutil.Decode[nftTablesJSON](res.Stdout)
	if err != nil {
		return false, fmt.Errorf("decode nftables tables: %w", err)
	}
	for _, item := range parsed.NFTables {
		if item.Table != nil && item.Table.Family == "inet" && item.Table.Name == tableName {
			return true, nil
		}
	}
	return false, nil
}

// ListTableJSON returns the raw `nft -j list table inet <tableName>` output.
// If the table does not exist, it returns (nil, false, nil).
func ListTableJSON(ctx context.Context, tableName string) ([]byte, bool, error) {
	return listTable(ctx, tableName, "-j")
}

// ListTableText returns `nft list table inet <tableName>` output.
// When terse is true, `-t` is passed so set elements are omitted.
// If the table does not exist, it returns ("", false, nil).
func ListTableText(ctx context.Context, tableName string, terse bool) (string, bool, error) {
	var flags []string
	if terse {
		flags = append(flags, "-t")
	}
	raw, exists, err := listTable(ctx, tableName, flags...)
	return string(raw), exists, err
}

func listTable(ctx context.Context, tableName string, flags ...string) ([]byte, bool, error) {
	tableName, err := normalizeTableName(tableName)
	if err != nil {
		return nil, false, err
	}
	res, err := process.Run(ctx, process.RunSpec{
		Path:    nftBin,
		Args:    append(flags, "list", "table", "inet", tableName),
		Timeout: policy.NFTCommandTimeout,
	})
	if err != nil {
		// Probe only after a failed listing. Localized stderr is a poor API.
		if res.ExitCode > 0 {
			if exists, probeErr := TableExists(ctx, tableName); probeErr == nil && !exists {
				return nil, false, nil
			}
		}
		return nil, false, fmt.Errorf("list nftables table %q: %w", tableName, err)
	}
	return res.Stdout, true, nil
}

// Apply replaces the JustClash inet nftables table atomically via `nft -f -`.
// Returns non-fatal warnings.
func Apply(ctx context.Context, cfg Config) ([]string, error) {
	if !cfg.ApplyChanges {
		return []string{"firewall rules generation is disabled"}, nil
	}
	prep, err := prepareInputs(cfg)
	if err != nil {
		return nil, err
	}
	if err := runNFTWriter(ctx, func(w io.Writer) error {
		return writeReplaceScript(w, cfg, prep)
	}); err != nil {
		return nil, fmt.Errorf("apply nftables rules for table %q: %w", prep.tableName, err)
	}
	return append([]string(nil), prep.warnings...), nil
}

// UpdateStaticSets refreshes ruleset_static_ips and ruleset_source_ips (and IPv6 counterparts
// when ipv6Enabled is true) atomically without recreating the table or touching rules.
func UpdateStaticSets(ctx context.Context, tableName string, staticIPs, staticSourceIPs []string, ipv6Enabled bool) error {
	tableName, err := normalizeTableName(tableName)
	if err != nil {
		return err
	}
	st4, err := rulesets.ParseIPs(staticIPs, 4)
	if err != nil {
		return fmt.Errorf("parse static IPv4: %w", err)
	}
	src4, err := rulesets.ParseIPs(staticSourceIPs, 4)
	if err != nil {
		return fmt.Errorf("parse source IPv4: %w", err)
	}
	updates := []setUpdate{
		{name: "ruleset_static_ips", prefixes: st4},
		{name: "ruleset_source_ips", prefixes: src4},
	}
	if ipv6Enabled {
		st6, err := rulesets.ParseIPs(staticIPs, 6)
		if err != nil {
			return fmt.Errorf("parse static IPv6: %w", err)
		}
		src6, err := rulesets.ParseIPs(staticSourceIPs, 6)
		if err != nil {
			return fmt.Errorf("parse source IPv6: %w", err)
		}
		updates = append(updates,
			setUpdate{name: "ruleset6_static_ips", prefixes: st6},
			setUpdate{name: "ruleset6_source_ips", prefixes: src6},
		)
	}
	if err := runNFTWriter(ctx, func(w io.Writer) error {
		return writeSetReplaceScript(w, tableName, updates...)
	}); err != nil {
		return fmt.Errorf("update static sets in table %q: %w", tableName, err)
	}
	return nil
}

// Remove deletes the named inet nftables table if present. Absence is not an error.
func Remove(ctx context.Context, tableName string) error {
	tableName, err := normalizeTableName(tableName)
	if err != nil {
		return err
	}
	if err := runNFTScript(ctx, deleteTableScript(tableName)); err != nil {
		return fmt.Errorf("delete nftables table %q: %w", tableName, err)
	}
	return nil
}

// PopulateRulesetFile reads IPv4/IPv6 CIDRs from filePath and replaces ruleset_<safeName>
// (and ruleset6_<safeName> when ipv6Enabled is true) atomically via `nft -f -`.
func PopulateRulesetFile(ctx context.Context, tableName, safeName, filePath string, ipv6Enabled bool) error {
	tableName, err := normalizeTableName(tableName)
	if err != nil {
		return err
	}
	if !isIdent(safeName) {
		return fmt.Errorf("invalid nftables set suffix %q", safeName)
	}
	v4, v6, err := rulesets.ReadCIDRFile(filePath, ipv6Enabled)
	if err != nil {
		return err
	}
	updates := []setUpdate{{name: "ruleset_" + safeName, prefixes: v4}}
	if ipv6Enabled {
		updates = append(updates, setUpdate{name: "ruleset6_" + safeName, prefixes: v6})
	}
	if err := runNFTWriter(ctx, func(w io.Writer) error {
		return writeSetReplaceScript(w, tableName, updates...)
	}); err != nil {
		return fmt.Errorf("populate nftables ruleset %s in table %q: %w", safeName, tableName, err)
	}
	return nil
}

// PopulatePrefixes flushes setName in tableName (inet) and inserts merged prefixes via `nft -f -`.
func PopulatePrefixes(ctx context.Context, tableName, setName string, prefixes []netip.Prefix) error {
	tableName, err := normalizeTableName(tableName)
	if err != nil {
		return err
	}
	if !isIdent(setName) {
		return fmt.Errorf("invalid nftables set name %q", setName)
	}
	if err := runNFTWriter(ctx, func(w io.Writer) error {
		return writeSetReplaceScript(w, tableName, setUpdate{name: setName, prefixes: prefixes})
	}); err != nil {
		return fmt.Errorf("populate nftables set %s.%s: %w", tableName, setName, err)
	}
	return nil
}

func runNFTScript(ctx context.Context, script string) error {
	return runNFTWriter(ctx, func(w io.Writer) error {
		_, err := io.WriteString(w, script)
		return err
	})
}

func runNFTWriter(ctx context.Context, writeFn func(io.Writer) error) error {
	pr, pw := io.Pipe()
	writeErrCh := make(chan error, 1)
	go func() {
		bw := bufio.NewWriterSize(pw, 32*1024)
		err := writeFn(bw)
		if err == nil {
			err = bw.Flush()
		}
		_ = pw.CloseWithError(err)
		writeErrCh <- err
	}()

	_, runErr := process.Run(ctx, process.RunSpec{
		Path:    nftBin,
		Args:    []string{"-f", "-"},
		Stdin:   pr,
		Timeout: policy.NFTCommandTimeout,
	})
	_ = pr.Close()
	writeErr := <-writeErrCh
	if runErr != nil {
		return runErr
	}
	return writeErr
}

func normalizeTableName(tableName string) (string, error) {
	if tableName == "" {
		tableName = defaults.NFTableName
	}
	if !isIdent(tableName) {
		return "", fmt.Errorf("invalid nftables table name %q", tableName)
	}
	return tableName, nil
}

func isIdent(s string) bool {
	return identPattern.MatchString(s)
}

func filterIfNames(raw []string) ([]string, error) {
	var out []string
	seen := make(map[string]struct{})
	for _, item := range raw {
		name := strings.TrimSpace(item)
		if name == "" {
			continue
		}
		if len(name) > maxIfNameLen {
			return nil, fmt.Errorf("interface name %q exceeds %d bytes", name, maxIfNameLen)
		}
		if !ifNamePattern.MatchString(name) {
			return nil, fmt.Errorf("invalid character in interface name %q", name)
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out, nil
}

func prepareInputs(cfg Config) (*preparedInputs, error) {
	tableName, err := normalizeTableName(cfg.TableName)
	if err != nil {
		return nil, err
	}
	if cfg.TProxyPort == 0 {
		return nil, errors.New("tproxy port must be non-zero")
	}
	inputIfaces, err := filterIfNames(cfg.InputInterfaces)
	if err != nil {
		return nil, fmt.Errorf("input interfaces: %w", err)
	}
	if len(inputIfaces) == 0 {
		return nil, errors.New("at least one inbound interface is required")
	}
	dnsRedirIfaces, err := filterIfNames(cfg.ExcludedHijackDNSInterfaces)
	if err != nil {
		return nil, fmt.Errorf("dns redirect interfaces: %w", err)
	}

	fakeIP4, err := rulesets.ParseIPs([]string{cfg.FakeIPRange}, 4)
	if err != nil || len(fakeIP4) == 0 {
		return nil, fmt.Errorf("invalid fake-ip IPv4 range %q", cfg.FakeIPRange)
	}
	var fakeIP6 []netip.Prefix
	if cfg.IPv6Enabled {
		fakeIP6, err = rulesets.ParseIPs([]string{cfg.FakeIPRange6}, 6)
		if err != nil || len(fakeIP6) == 0 {
			return nil, fmt.Errorf("invalid fake-ip IPv6 range %q", cfg.FakeIPRange6)
		}
	}

	privateIP4, err := rulesets.ParseIPs(DefaultPrivateIPv4, 4)
	if err != nil {
		return nil, err
	}
	var privateIP6 []netip.Prefix
	if cfg.IPv6Enabled || cfg.RejectForwardedIPv6 {
		privateIP6, err = rulesets.ParseIPs(DefaultPrivateIPv6, 6)
		if err != nil {
			return nil, err
		}
	}

	excludedIP4, err := rulesets.ParseIPs(cfg.ExcludedIPs, 4)
	if err != nil {
		return nil, fmt.Errorf("parse excluded IPv4: %w", err)
	}
	var excludedIP6 []netip.Prefix
	if cfg.IPv6Enabled || cfg.RejectForwardedIPv6 || cfg.ExcludedHijackDNSPort > 0 {
		excludedIP6, err = rulesets.ParseIPs(cfg.ExcludedIPs, 6)
		if err != nil {
			return nil, fmt.Errorf("parse excluded IPv6: %w", err)
		}
	}

	var dohIP4, dohIP6 []netip.Prefix
	if cfg.DoHMode == "DROP" {
		dohIP4, err = rulesets.ParseIPs(cfg.DoHIPv4, 4)
		if err != nil {
			return nil, fmt.Errorf("parse DoH IPv4 list: %w", err)
		}
		if cfg.IPv6Enabled {
			dohIP6, err = rulesets.ParseIPs(cfg.DoHIPv6, 6)
			if err != nil {
				return nil, fmt.Errorf("parse DoH IPv6 list: %w", err)
			}
		}
	}

	staticIP4, err := rulesets.ParseIPs(cfg.StaticIPs, 4)
	if err != nil {
		return nil, fmt.Errorf("parse static IPv4: %w", err)
	}
	sourceIP4, err := rulesets.ParseIPs(cfg.StaticSourceIPs, 4)
	if err != nil {
		return nil, fmt.Errorf("parse source IPv4: %w", err)
	}
	var staticIP6, sourceIP6 []netip.Prefix
	if cfg.IPv6Enabled {
		staticIP6, err = rulesets.ParseIPs(cfg.StaticIPs, 6)
		if err != nil {
			return nil, fmt.Errorf("parse static IPv6: %w", err)
		}
		sourceIP6, err = rulesets.ParseIPs(cfg.StaticSourceIPs, 6)
		if err != nil {
			return nil, fmt.Errorf("parse source IPv6: %w", err)
		}
	}

	excludedMACs := ParseMACs(cfg.ExcludedMACs)
	excludedUIDs, warnings := ResolveSkuidExclusions(cfg.ExcludedUIDs)

	if cfg.ExcludedHijackDNSPort == 0 &&
		(len(excludedIP4) > 0 || len(excludedIP6) > 0 || len(excludedMACs) > 0 || len(dnsRedirIfaces) > 0) {
		warnings = append(warnings, "cannot apply nftables DNS redirect to a separate resolver: DNS redirect port is not configured")
	}

	prepared := make([]preparedRuleset, 0, len(cfg.Rulesets))
	seenSafe := make(map[string]struct{}, len(cfg.Rulesets))
	for _, ref := range cfg.Rulesets {
		safe := SanitizeSetName(ref.Name)
		if safe == "" {
			continue
		}
		if _, dup := seenSafe[safe]; dup {
			continue
		}
		seenSafe[safe] = struct{}{}
		filePath := rulesets.FilePath(ref, cfg.RulesWorkdirPath)
		prepared = append(prepared, preparedRuleset{
			safeName: safe,
			filePath: filePath,
		})
	}

	return &preparedInputs{
		tableName:      tableName,
		fakeIP4:        fakeIP4,
		fakeIP6:        fakeIP6,
		privateIP4:     privateIP4,
		privateIP6:     privateIP6,
		staticIP4:      staticIP4,
		staticIP6:      staticIP6,
		sourceIP4:      sourceIP4,
		sourceIP6:      sourceIP6,
		dohIP4:         dohIP4,
		dohIP6:         dohIP6,
		excludedIP4:    excludedIP4,
		excludedIP6:    excludedIP6,
		excludedMACs:   excludedMACs,
		excludedPorts:  ParsePorts(cfg.ExcludedPorts),
		routerPorts:    ParsePorts(cfg.ExcludedPortsRouter),
		excludedUIDs:   excludedUIDs,
		inputIfaces:    inputIfaces,
		dnsRedirIfaces: dnsRedirIfaces,
		rulesets:       prepared,
		warnings:       warnings,
	}, nil
}
