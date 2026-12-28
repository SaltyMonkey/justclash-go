package policy

import "time"

const (
	// External HTTP downloads. The overall timeout includes reading the body.
	HTTPConnectTimeout        = 15 * time.Second
	HTTPTLSHandshakeTimeout   = 15 * time.Second
	HTTPResponseHeaderTimeout = 15 * time.Second
	HTTPIdleConnTimeout       = 30 * time.Second
	HTTPTimeout               = 2 * time.Minute
	DataUpdateTimeout         = 2 * time.Minute // Entire background catalog update.

	// Control socket. Stop and data update return an acknowledgement.
	ControlStatusTimeout     = 2 * time.Second
	ControlStopTimeout       = 2 * time.Second
	ControlBackupTimeout     = 15 * time.Second
	ControlActionTimeout     = 45 * time.Second
	ControlReadHeaderTimeout = 5 * time.Second
	ControlShutdownTimeout   = 3 * time.Second
	SocketProbeTimeout       = 1500 * time.Millisecond

	// Mihomo runtime API and command execution.
	RuntimeHTTPTimeout    = 10 * time.Second
	ProviderUpdateTimeout = 30 * time.Second
	ReloadHTTPTimeout     = 15 * time.Second
	DelayRequestGrace     = 5 * time.Second // Added to the requested latency test timeout.
	VersionCmdTimeout     = 5 * time.Second
	ValidateCmdTimeout    = 30 * time.Second

	// Supervision. Give the process time to exit after forced termination.
	CoreStopGrace        = 5 * time.Second
	CoreStopTimeout      = CoreStopGrace + 2*time.Second
	StopWaitTimeout      = 10 * time.Second
	CoreHealthInterval   = 30 * time.Second
	CoreHealthTimeout    = 3 * time.Second
	CoreHealthyThreshold = 30 * time.Second // Reset the restart budget after stable uptime.

	// OpenWrt commands.
	CronCmdTimeout    = 10 * time.Second
	UCICommandTimeout = 15 * time.Second
	NFTCommandTimeout = 15 * time.Second
)

// CoreRetryBackoffs returns the delay schedule between Mihomo restart attempts.
func CoreRetryBackoffs() []time.Duration {
	return []time.Duration{
		time.Second,
		3 * time.Second,
		10 * time.Second,
	}
}

// PortOccupancyBackoffs returns the default retry schedule for initial port checks.
func PortOccupancyBackoffs() []time.Duration {
	return []time.Duration{
		250 * time.Millisecond,
		500 * time.Millisecond,
		time.Second,
	}
}

// RulesetWatcherRetryBackoffs returns the delay schedule for restarting a stopped ruleset watcher.
func RulesetWatcherRetryBackoffs() []time.Duration {
	return []time.Duration{
		time.Second,
		3 * time.Second,
		10 * time.Second,
		30 * time.Second,
		time.Minute,
		5 * time.Minute,
		15 * time.Minute,
		time.Hour,
	}
}

// NetlinkWatcherRetryBackoffs returns the delay schedule for resubscribing netlink watchers.
func NetlinkWatcherRetryBackoffs() []time.Duration {
	return []time.Duration{
		time.Second,
		3 * time.Second,
		10 * time.Second,
		30 * time.Second,
		time.Minute,
		5 * time.Minute,
		15 * time.Minute,
		time.Hour,
	}
}
