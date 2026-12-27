package cert

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	fsutil "github.com/SaltyMonkey/justclash-go/src/internal/fsutil"
)

const (
	// ValidityDays matches the self-signed certificate lifetime from cert.sh.
	ValidityDays = 3650

	// CertFileMode matches chmod 644 for the controller certificate.
	CertFileMode os.FileMode = 0o644
)

// Paths holds the certificate and private key file paths.
type Paths struct {
	CertPath string
	KeyPath  string
}

// ParseSANs parses SAN entries in DNS:name or IP:address form.
func ParseSANs(entries []string) (dnsNames []string, ipAddrs []net.IP, err error) {
	if len(entries) == 0 {
		return nil, nil, errors.New("expected at least one SAN entry in DNS:name or IP:address form")
	}

	for _, raw := range entries {
		switch {
		case strings.HasPrefix(raw, "DNS:"):
			name := strings.TrimPrefix(raw, "DNS:")
			if name == "" {
				return nil, nil, fmt.Errorf("invalid SAN entry %q: empty DNS name", raw)
			}
			dnsNames = append(dnsNames, name)

		case strings.HasPrefix(raw, "IP:"):
			addrStr := strings.TrimPrefix(raw, "IP:")
			addr, parseErr := netip.ParseAddr(addrStr)
			if parseErr != nil {
				return nil, nil, fmt.Errorf("invalid SAN IP entry %q: %w", raw, parseErr)
			}
			ipAddrs = append(ipAddrs, net.IP(addr.AsSlice()))

		default:
			return nil, nil, fmt.Errorf("expected SAN entries in DNS:name or IP:address form, got %q", raw)
		}
	}

	return dnsNames, ipAddrs, nil
}

// Generate creates a self-signed EC P-256 server certificate and saves it to dest.
func Generate(dest Paths, sanEntries []string) error {
	dnsNames, ipAddrs, err := ParseSANs(sanEntries)
	if err != nil {
		return err
	}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("generate EC P-256 key: %w", err)
	}

	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return fmt.Errorf("generate certificate serial: %w", err)
	}

	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName: constants.DisplayName,
		},
		NotBefore:             now,
		NotAfter:              now.AddDate(0, 0, ValidityDays),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  false,
		DNSNames:              dnsNames,
		IPAddresses:           ipAddrs,
	}

	certDER, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return fmt.Errorf("create certificate: %w", err)
	}

	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return fmt.Errorf("marshal private key: %w", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})

	return SavePair(dest, certPEM, keyPEM)
}

// SavePair validates that certPEM and keyPEM match and writes them atomically to dest.
func SavePair(dest Paths, certPEM, keyPEM []byte) error {
	if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
		return fmt.Errorf("TLS certificate and private key do not form a valid pair: %w", err)
	}

	for _, dir := range []string{filepath.Dir(dest.CertPath), filepath.Dir(dest.KeyPath)} {
		if err := os.MkdirAll(dir, fsutil.DirModePrivate); err != nil {
			return fmt.Errorf("create TLS directory %q: %w", dir, err)
		}
	}

	if err := fsutil.WriteFileAtomic(dest.CertPath, certPEM, CertFileMode); err != nil {
		return fmt.Errorf("save TLS certificate: %w", err)
	}
	if err := fsutil.WriteFileAtomic(dest.KeyPath, keyPEM, fsutil.FileModePrivate); err != nil {
		return fmt.Errorf("save TLS private key: %w", err)
	}
	return nil
}

func normalizeCertToPEM(raw []byte) ([]byte, error) {
	// Keep PEM chains verbatim; parsing a single DER cert would drop intermediates.
	if bytes.Contains(raw, []byte("-----BEGIN CERTIFICATE-----")) {
		return raw, nil
	}
	if _, err := x509.ParseCertificate(raw); err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: raw}), nil
}

func normalizeKeyToPEM(raw []byte) ([]byte, error) {
	der := raw
	if bytes.Contains(raw, []byte("-----BEGIN ")) {
		block, err := findPrivateKeyBlock(raw)
		if err != nil {
			return nil, err
		}
		der = block.Bytes
	}

	key, err := parsePrivateKeyDER(der)
	if err != nil {
		return nil, err
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8}), nil
}

func findPrivateKeyBlock(raw []byte) (*pem.Block, error) {
	rest := raw
	for {
		block, next := pem.Decode(rest)
		if block == nil {
			return nil, errors.New("no private key PEM block found")
		}
		rest = next
		if !strings.Contains(block.Type, "PRIVATE KEY") {
			continue
		}
		if block.Type == "ENCRYPTED PRIVATE KEY" || strings.Contains(block.Headers["Proc-Type"], "ENCRYPTED") {
			return nil, errors.New("encrypted private keys are not supported")
		}
		return block, nil
	}
}

func parsePrivateKeyDER(der []byte) (any, error) {
	if key, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		return key, nil
	}
	if key, err := x509.ParseECPrivateKey(der); err == nil {
		return key, nil
	}
	if key, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return key, nil
	}
	return nil, errors.New("unsupported or invalid private key format")
}
