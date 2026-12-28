package paths

import "github.com/SaltyMonkey/justclash-go/src/app/constants"

const (
	CorePath        = "/usr/bin/" + constants.CoreBinName
	CoreWorkdirPath = "/tmp/" + constants.ProgName
	InitdPath       = "/etc/init.d/" + constants.ProgName
	ProgPath        = "/usr/bin/" + constants.ProgName
	ProgEtcDir      = "/etc/" + constants.ProgName

	EtcConfigDir      = "/etc/config"
	DefaultConfigPath = ProgEtcDir + "/default.config"
	ConfigPath        = EtcConfigDir + "/" + constants.ProgName
	ConfigBakPath     = EtcConfigDir + "/" + constants.ProgName + ".bak"
	ConfigBackupDir   = "/tmp"
	ResolvConfPath    = "/etc/resolv.conf"

	ZapretInitdPath        = "/etc/init.d/zapret"
	Zapret2InitdPath       = "/etc/init.d/zapret2"
	ByeDPIInitdPath        = "/etc/init.d/byedpi"
	YoutubeUnblockInitPath = "/etc/init.d/youtubeUnblock"
	B4InitdPath            = "/etc/init.d/b4"
	AetherInitdPath        = "/etc/init.d/aether"
	PodkopInitdPath        = "/etc/init.d/podkop"
	TachyonInitdPath       = "/etc/init.d/tachyon"
	ForkopInitdPath        = "/etc/init.d/forkop"
	Passwall2InitdPath     = "/etc/init.d/passwall2"
	SingBoxInitdPath       = "/etc/init.d/sing-box"
	NikkiInitdPath         = "/etc/init.d/nikki"
	NetshiftInitdPath      = "/etc/init.d/netshift"

	DefaultUHTTPDCertPath = "/etc/uhttpd.crt"
	DefaultUHTTPDKeyPath  = "/etc/uhttpd.key"
)
