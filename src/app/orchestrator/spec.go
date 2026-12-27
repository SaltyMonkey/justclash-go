package orchestrator

import (
	"fmt"
	"os"
	"strings"
	"time"

	config "github.com/SaltyMonkey/justclash-go/src/app/config"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	network "github.com/SaltyMonkey/justclash-go/src/app/network"
	workdir "github.com/SaltyMonkey/justclash-go/src/app/workdir"
	logging "github.com/SaltyMonkey/justclash-go/src/internal/logging"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

// Options configures paths and logger used by Orchestrator.
type Options struct {
	ConfigPath            string
	CorePath              string
	WorkdirPath           string
	RulesWorkdirPath      string
	CacheDBPath           string
	PersistentRulesPath   string
	PersistentCachePath   string
	OutputConfigPath      string
	StatePath             string
	CoreUnixSocketPath    string
	ControlSocketPath     string
	DashboardPath         string
	RulesetsFile          string
	UserRulesetsFile      string
	BlockRulesetsFile     string
	UserBlockRulesetsFile string
	UserAgentsFile        string
	DoHFile               string
	ResolvConfPath        string
	Procd                 bool
	WaitWANMax            time.Duration
	BootDelay             time.Duration
	Logger                *logging.Logger
}

// DefaultOptions returns Options populated with packaged OpenWrt paths.
func DefaultOptions() Options {
	return Options{
		ConfigPath:            paths.ConfigPath,
		CorePath:              paths.CorePath,
		WorkdirPath:           paths.CoreWorkdirPath,
		RulesWorkdirPath:      paths.CoreWorkdirRulesPath,
		CacheDBPath:           paths.CoreWorkdirCacheDBPath,
		PersistentRulesPath:   paths.SymlinkDirRulesets,
		PersistentCachePath:   paths.SymlinkCacheDBPath,
		OutputConfigPath:      paths.OutputConfigPath,
		StatePath:             paths.StatePath,
		CoreUnixSocketPath:    paths.CoreUnixSocketPath,
		ControlSocketPath:     paths.ControlSocketPath,
		DashboardPath:         paths.DashboardPath,
		RulesetsFile:          paths.RulesetsFile,
		UserRulesetsFile:      paths.UserRulesetsFile,
		BlockRulesetsFile:     paths.RulesetsBlocksFile,
		UserBlockRulesetsFile: paths.UserRulesetsBlocksFile,
		UserAgentsFile:        paths.UserAgentsFile,
		DoHFile:               paths.DoHFile,
		ResolvConfPath:        paths.ResolvConfPath,
	}
}

type coreProcessSpec struct {
	CorePath           string `json:"core_path"`
	CoreSize           int64  `json:"core_size"`
	CoreModUnix        int64  `json:"core_mod_unix"`
	MemLimitMiB        int    `json:"mem_limit_mib"`
	GOGC               int    `json:"gogc"`
	GOMAXPROCS         int    `json:"gomaxprocs"`
	DisableSystemCA    bool   `json:"disable_system_ca"`
	DisableEmbedCA     bool   `json:"disable_embed_ca"`
	PersistentExtRules bool   `json:"persistent_ext_rules"`
	PersistentCache    bool   `json:"persistent_cache"`
	TProxyPort         int    `json:"tproxy_port"`
	DNSListenPort      int    `json:"dns_listen_port"`
	ControllerBindAddr string `json:"controller_bind_addr"`
	ControllerUnixPath string `json:"controller_unix_path"`
	// Mihomo watches the certificate and key files and reloads valid pairs in place.
	// Hash only the TLS flag and paths so renewal alone does not restart the core.
	APITLS     bool     `json:"api_tls"`
	APITLSCert string   `json:"api_tls_cert"`
	APITLSKey  string   `json:"api_tls_key"`
	SafePaths  []string `json:"safe_paths,omitempty"`
}

func (c coreProcessSpec) env() []string {
	// Always override GOMEMLIMIT and GOGC (core_supervisor also clears inherited GOMAXPROCS)
	// so mihomo never inherits the orchestrator's caps from init.d.
	env := make([]string, 0, 6)
	if c.MemLimitMiB > 0 {
		env = append(env, fmt.Sprintf("GOMEMLIMIT=%dMiB", c.MemLimitMiB))
	} else {
		env = append(env, "GOMEMLIMIT=off")
	}
	if c.GOGC > 0 {
		env = append(env, fmt.Sprintf("GOGC=%d", c.GOGC))
	} else {
		env = append(env, "GOGC=100")
	}
	if c.GOMAXPROCS > 0 {
		env = append(env, fmt.Sprintf("GOMAXPROCS=%d", c.GOMAXPROCS))
	}
	if c.DisableSystemCA {
		env = append(env, "DISABLE_SYSTEM_CA=1")
	}
	if c.DisableEmbedCA {
		env = append(env, "DISABLE_EMBED_CA=1")
	}
	if len(c.SafePaths) > 0 {
		env = append(env, "SAFE_PATHS="+strings.Join(c.SafePaths, ":"))
	}
	return env
}

type runtimeSnapshot struct {
	coreSpec       coreProcessSpec
	network        network.Spec
	layers         workdir.LayerHashes
	controllerBind string
	stateRulesets  []workdir.IPCIDRRuleset
}

func buildSnapshot(
	cfg *uci.Config,
	opts Options,
	controllerBindAddr string,
	staticIPs, staticSourceIPs []string,
	ipRulesets []workdir.IPCIDRRuleset,
	safePaths []string,
) (*runtimeSnapshot, error) {
	settingsSec, ok := cfg.Section("settings")
	if !ok {
		return nil, fmt.Errorf("missing required UCI section: settings")
	}
	proxySec, ok := cfg.Section("proxy")
	if !ok {
		return nil, fmt.Errorf("missing required UCI section: proxy")
	}

	tproxyPort := proxySec.GetIntOr("tproxy_port", defaults.TProxyPort)
	dnsListenPort := proxySec.GetIntOr("dns_listen_port", defaults.DNSListenPort)

	var coreSize, coreMod int64
	if info, err := os.Stat(opts.CorePath); err == nil {
		coreSize = info.Size()
		coreMod = info.ModTime().Unix()
	}

	apiTLS := proxySec.GetBoolOr("api_tls", defaults.APITLS)
	apiTLSCert := proxySec.GetTrimmedOr("api_tls_cert", paths.DefaultAPITLSCertPath)
	apiTLSKey := proxySec.GetTrimmedOr("api_tls_key", paths.DefaultAPITLSKeyPath)
	persistentExtRules := settingsSec.GetBoolOr("mihomo_persistent_ext_rules", defaults.MihomoPersistentExtRules)

	coreSpec := coreProcessSpec{
		CorePath:           opts.CorePath,
		CoreSize:           coreSize,
		CoreModUnix:        coreMod,
		MemLimitMiB:        settingsSec.GetIntOr("mihomo_mem_limit", defaults.MihomoMemLimit),
		GOGC:               settingsSec.GetIntOr("mihomo_gogc", defaults.MihomoGOGC),
		GOMAXPROCS:         settingsSec.GetIntOr("mihomo_gomaxprocs", defaults.MihomoGOMaxProcs),
		DisableSystemCA:    settingsSec.GetBoolOr("mihomo_disable_system_ca", false),
		DisableEmbedCA:     settingsSec.GetBoolOr("mihomo_disable_embed_ca", false),
		PersistentExtRules: persistentExtRules,
		PersistentCache:    settingsSec.GetBoolOr("mihomo_persistent_cache", defaults.MihomoPersistentCache),
		TProxyPort:         tproxyPort,
		DNSListenPort:      dnsListenPort,
		ControllerBindAddr: controllerBindAddr,
		ControllerUnixPath: opts.CoreUnixSocketPath,
		APITLS:             apiTLS,
		APITLSCert:         apiTLSCert,
		APITLSKey:          apiTLSKey,
		SafePaths:          safePaths,
	}

	spec, layers, err := network.BuildSpec(network.SpecInput{
		Config:           cfg,
		Settings:         settingsSec,
		Proxy:            proxySec,
		TProxyPort:       tproxyPort,
		DNSListenPort:    dnsListenPort,
		DoHFile:          opts.DoHFile,
		RulesWorkdirPath: opts.RulesWorkdirPath,
		StaticIPs:        staticIPs,
		StaticSourceIPs:  staticSourceIPs,
		Rulesets:         ipRulesets,
	})
	if err != nil {
		return nil, err
	}
	layers.CoreProcess, err = workdir.HashValue(coreSpec)
	if err != nil {
		return nil, err
	}

	return &runtimeSnapshot{
		coreSpec:       coreSpec,
		network:        spec,
		layers:         layers,
		controllerBind: controllerBindAddr,
		stateRulesets:  ipRulesets,
	}, nil
}

func buildSafePaths(opts Options, apiTLS bool, apiTLSCert, apiTLSKey string, persistentExtRules bool, files config.RulesetSnapshot) []string {
	var out []string
	seen := make(map[string]struct{})
	add := func(p string) {
		p = strings.TrimSpace(p)
		if !isSafePathEntry(p) {
			return
		}
		if _, dup := seen[p]; dup {
			return
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}

	add(opts.DashboardPath)
	if apiTLS {
		add(apiTLSCert)
		add(apiTLSKey)
	}
	if persistentExtRules {
		add(opts.PersistentRulesPath)
	}

	for _, filePath := range []string{opts.UserRulesetsFile, opts.UserBlockRulesetsFile} {
		for _, entry := range files.Entries(filePath) {
			add(entry.URL)
		}
	}
	return out
}

func isSafePathEntry(p string) bool {
	if !strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") {
		return false
	}
	if strings.ContainsRune(p, ':') {
		return false
	}
	if strings.HasSuffix(p, "/.") || strings.HasSuffix(p, "/..") ||
		strings.Contains(p, "/./") || strings.Contains(p, "/../") {
		return false
	}
	return true
}
