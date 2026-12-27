package workdir

import (
	"fmt"
	"io"

	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
)

// Keep the legacy "uci" label and field order so existing state.json fingerprints remain valid.
func writePlatformFingerprint(h io.Writer, configHash, controllerBindAddr string) {
	_, _ = fmt.Fprintf(h, "generator=%s|uci=%s|controller=%s|tproxy-mark=%d|core-mark=%d",
		constants.Version,
		configHash,
		controllerBindAddr,
		defaults.NFTableFwmarkFinal,
		defaults.NFTableFwmarkProxy,
	)
}
