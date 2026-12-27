package cert

import (
	"fmt"
	"os"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

// UHTTPDConfigPath is the OpenWrt UCI configuration file for uhttpd.
const UHTTPDConfigPath = paths.EtcConfigDir + "/uhttpd"

// ResolvePaths reads proxy.api_tls_cert and proxy.api_tls_key from configPath,
// falling back to the built-in defaults if the file or options are absent.
func ResolvePaths(configPath string) Paths {
	filePaths := Paths{
		CertPath: paths.DefaultAPITLSCertPath,
		KeyPath:  paths.DefaultAPITLSKeyPath,
	}

	cfg, err := uci.ParseFile(configPath)
	if err != nil {
		return filePaths
	}
	proxy, ok := cfg.Section("proxy")
	if !ok {
		return filePaths
	}
	if v := strings.TrimSpace(proxy.GetOr("api_tls_cert", "")); v != "" {
		filePaths.CertPath = v
	}
	if v := strings.TrimSpace(proxy.GetOr("api_tls_key", "")); v != "" {
		filePaths.KeyPath = v
	}
	return filePaths
}

// ResolveUHTTPDPaths reads main.cert and main.key from uhttpdConfigPath,
// falling back to /etc/uhttpd.crt and /etc/uhttpd.key.
func ResolveUHTTPDPaths(uhttpdConfigPath string) Paths {
	filePaths := Paths{
		CertPath: paths.DefaultUHTTPDCertPath,
		KeyPath:  paths.DefaultUHTTPDKeyPath,
	}

	cfg, err := uci.ParseFile(uhttpdConfigPath)
	if err != nil {
		return filePaths
	}
	mainSec, ok := cfg.Section("main")
	if !ok {
		return filePaths
	}
	if v := strings.TrimSpace(mainSec.GetOr("cert", "")); v != "" {
		filePaths.CertPath = v
	}
	if v := strings.TrimSpace(mainSec.GetOr("key", "")); v != "" {
		filePaths.KeyPath = v
	}
	return filePaths
}

// CopyFromUHTTPD converts (if DER) or preserves (if PEM chain) the uhttpd
// certificate and private key, verifies the pair, and saves them to dest.
func CopyFromUHTTPD(dest, src Paths) error {
	rawCert, err := os.ReadFile(src.CertPath)
	if err != nil {
		return fmt.Errorf("read uhttpd certificate %q: %w", src.CertPath, err)
	}
	rawKey, err := os.ReadFile(src.KeyPath)
	if err != nil {
		return fmt.Errorf("read uhttpd private key %q: %w", src.KeyPath, err)
	}

	certPEM, err := normalizeCertToPEM(rawCert)
	if err != nil {
		return fmt.Errorf("convert uhttpd certificate to PEM: %w", err)
	}
	keyPEM, err := normalizeKeyToPEM(rawKey)
	if err != nil {
		return fmt.Errorf("convert uhttpd private key to PEM: %w", err)
	}

	return SavePair(dest, certPEM, keyPEM)
}
