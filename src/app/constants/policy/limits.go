package policy

// Byte limits for downloads handled by the JustClash Go client.
const (
	// Core metadata is buffered in memory. Each limit applies to one response.
	MaxReleaseBodyBytes  = 8 << 20   // 8 MiB for the latest release or a release list.
	MaxVersionBodyBytes  = 4 << 10   // 4 KiB for version.txt.
	MaxChecksumBodyBytes = 256 << 10 // 256 KiB for checksums.txt.

	// Bound both the downloaded archive and the total output of all gzip members.
	MaxCoreArchiveBytes = 32 << 20 // 32 MiB compressed.
	MaxCoreBinaryBytes  = 74 << 20 // 74 MiB uncompressed.

	// 8 MiB per service catalog (rulesets, block rulesets, user agents or DoH).
	MaxDataFileBytes = 8 << 20
)

const (
	// Redirects are counted per request.
	MaxHTTPRedirects = 10

	// Archive payload per file and trailing TAR padding after the end marker.
	MaxBackupEntryBytes   = 10 << 20
	MaxBackupPaddingBytes = 1 << 20

	// Control socket responses and in-memory event history.
	MaxControlBodyBytes   = 64 << 10 // Status and events.
	MaxControlActionBytes = 4 << 10
	EventHistoryCapacity  = 64

	// Mihomo API responses, streams and process logs.
	MaxAPIActionBytes     = 4 << 10 // Small responses and acknowledgements.
	MaxSocketErrorBytes   = 4 << 10 // Error details from control and runtime APIs.
	MaxAPIListBodyBytes   = 4 << 20
	MaxAPIStreamLineBytes = 64 << 10
	MaxMihomoLogLineBytes = 8 << 10
	CoreHealthMaxFailures = 3

	// Ruleset parser and validation limits, in bytes.
	MaxCIDRScanTokenBytes = 1 << 20
	MaxRulesetLocationLen = 4096
	MaxRulesetAuthLen     = 4096
)
