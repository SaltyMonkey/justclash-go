package defaults

import "github.com/SaltyMonkey/justclash-go/src/app/constants"

const (
	BindUnspecified = "-"

	NFTableName        = constants.ProgName + "_tproxy"
	NFTableFwmarkFinal = 4
	NFTableFwmarkProxy = 128
	NFRouteTable       = 100
	PBRPriority        = 169

	ExternalControllerPort = 9090
	DNSListenPort          = 1053
	DNSPort                = 53
	InboundPort            = 7890
	InboundExitRule        = "BY RULES"
	TProxyPort             = 7893

	TLSPort                = 443
	SecondaryTLSPort       = 8443
	HTTPPort               = 80
	SecondaryHTTPPortStart = 8080
	SecondaryHTTPPortEnd   = 8880
	SOCKSPort              = 1080
	SSHPort                = 22
	DoTPort                = 853
	SecondaryDoQPortSecond = 784
	SecondaryDoQPortThird  = 8853
	NTPPort                = 123
)
