package defaults

const (
	DashboardZashboardURL  = "https://github.com/Zephyruso/zashboard/releases/latest/download/dist-no-fonts.zip"
	DashboardMetaCubeXDURL = "https://github.com/MetaCubeX/metacubexd/archive/refs/heads/gh-pages.zip"
	DashboardYacdMetaURL   = "https://github.com/MetaCubeX/Yacd-meta/archive/refs/heads/gh-pages.zip"
	GeoSiteURL             = "https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geosite.dat"
	GeoIPURL               = "https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@release/geoip.dat"
	GeoDataUpdateInterval  = 24
	MihomoSourceCore       = "github"
	MihomoUpdateChannel    = "stable"
	MihomoGitHubRepo       = "SaltyMonkey/justclash-core-slim"
	MihomoRulesetsURL      = "https://cdn.jsdelivr.net/gh/SaltyMonkey/mrs-parsed-data@main/justclash"
	ExternalPanel          = "metacubexd"
	Proxy                  = "DIRECT"

	HealthCheckInterval      = 360
	GroupHealthCheckInterval = 180
	ProviderUpdateInterval   = 3600
	HealthCheckTimeout       = 5000
	RulesetInterval          = 172800
	HealthCheckURL           = "https://www.gstatic.com/generate_204"
	HealthCheckResult        = "200/204"
	HealthCheckMaxFailed     = 5
	SizeLimitBytes           = 10485760

	KeepAliveIdle     = 15
	KeepAliveInterval = 15
	CoreNTPInterval   = 60
	DNSCacheMaxSize   = 8192
	FakeIPTTL         = 10
	MihomoMemLimit    = 0
	MihomoGOGC        = 50
	MihomoGOMaxProcs  = 0
	// Total core start budget under procd: initial start plus 3 automatic restarts.
	CoreRestartRetries = 4

	ScheduledWorkStartCron = "0 5 * * *"
	ScheduledWorkStopCron  = "0 23 * * *"
	ConfigBackupCron       = "0 3 * * 0"
	ConfigBackupKeep       = 5

	APITLS                   = false
	MihomoPersistentExtRules = false
	MihomoPersistentCache    = false
	IPv6Enabled              = false
)
