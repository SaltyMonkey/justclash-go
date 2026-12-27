package paths

import "github.com/SaltyMonkey/justclash-go/src/app/constants"

const (
	LastExitFile           = "last_exit.json"
	CoreWorkdirRulesPath   = CoreWorkdirPath + "/rules"
	CoreWorkdirCacheDBPath = CoreWorkdirPath + "/cache.db"
	OutputConfigPath       = CoreWorkdirPath + "/config.json"
	StatePath              = CoreWorkdirPath + "/state.json"
	CoreUnixSocketPath     = CoreWorkdirPath + "/mihomo.sock"
	ControlSocketPath      = CoreWorkdirPath + "/control.sock"

	RulesetsFilename           = "rulesets.json"
	RulesetsBlocksFilename     = "block.rulesets.json"
	UserRulesetsFilename       = "user.rulesets.json"
	UserRulesetsBlocksFilename = "user.block.rulesets.json"
	UserAgentsFilename         = "user_agents.json"
	DoHFilename                = "doh.json"

	SymlinkDirRulesets     = ProgEtcDir + "/rules"
	SymlinkCacheDBPath     = ProgEtcDir + "/cache.db"
	RulesetsFile           = ProgEtcDir + "/" + RulesetsFilename
	RulesetsBlocksFile     = ProgEtcDir + "/" + RulesetsBlocksFilename
	UserRulesetsFile       = ProgEtcDir + "/" + UserRulesetsFilename
	UserRulesetsBlocksFile = ProgEtcDir + "/" + UserRulesetsBlocksFilename
	UserAgentsFile         = ProgEtcDir + "/" + UserAgentsFilename
	DoHFile                = ProgEtcDir + "/" + DoHFilename
	DashboardPath          = ProgEtcDir + "/dashboard"

	ConfigBackupPrefix = constants.ProgName + "-backup"
	ConfigBackupExt    = ".tar.gz"

	DefaultAPITLSCertPath = ProgEtcDir + "/api-cert.pem"
	DefaultAPITLSKeyPath  = ProgEtcDir + "/api-key.pem"
)
