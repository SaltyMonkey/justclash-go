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
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
)

func TestParseSANs(t *testing.T) {
	dns, ips, err := ParseSANs([]string{"DNS:router.lan", "IP:192.168.1.1", "IP:fd00::1"})
	if err != nil {
		t.Fatalf("ParseSANs failed: %v", err)
	}
	if len(dns) != 1 || dns[0] != "router.lan" {
		t.Fatalf("unexpected dns: %v", dns)
	}
	if len(ips) != 2 || ips[0].String() != "192.168.1.1" || ips[1].String() != "fd00::1" {
		t.Fatalf("unexpected ips: %v", ips)
	}

	for _, bad := range [][]string{nil, {"router.lan"}, {"DNS:"}, {"IP:999.1.1.1"}} {
		if _, _, err := ParseSANs(bad); err == nil {
			t.Errorf("ParseSANs(%v): expected error", bad)
		}
	}
}

func TestGenerateAndVerify(t *testing.T) {
	dir := t.TempDir()
	dest := Paths{
		CertPath: filepath.Join(dir, "tls", "api-cert.pem"),
		KeyPath:  filepath.Join(dir, "tls", "api-key.pem"),
	}

	if err := Generate(dest, []string{"DNS:openwrt.lan", "IP:192.168.1.1"}); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	certPEM, err := os.ReadFile(dest.CertPath)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM, err := os.ReadFile(dest.KeyPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
		t.Fatalf("generated pair invalid: %v", err)
	}

	block, _ := pem.Decode(certPEM)
	parsed, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Subject.CommonName != "JustClash" {
		t.Fatalf("CN = %q, want JustClash", parsed.Subject.CommonName)
	}
	if !parsed.BasicConstraintsValid || parsed.IsCA {
		t.Fatalf("expected BasicConstraintsValid=true and IsCA=false, got %v/%v", parsed.BasicConstraintsValid, parsed.IsCA)
	}
	if len(parsed.ExtKeyUsage) != 1 || parsed.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth {
		t.Fatalf("unexpected ExtKeyUsage: %v", parsed.ExtKeyUsage)
	}
	if len(parsed.DNSNames) != 1 || parsed.DNSNames[0] != "openwrt.lan" {
		t.Fatalf("unexpected DNSNames: %v", parsed.DNSNames)
	}
	if len(parsed.IPAddresses) != 1 || parsed.IPAddresses[0].String() != "192.168.1.1" {
		t.Fatalf("unexpected IPAddresses: %v", parsed.IPAddresses)
	}
}

func TestCopyFromUHTTPDConvertsDERAndPreservesPEMChain(t *testing.T) {
	dir := t.TempDir()
	certDER, keyDER := makeSelfSignedDER(t)
	otherCertDER, _ := makeSelfSignedDER(t)

	// DER conversion path.
	srcDER := Paths{
		CertPath: filepath.Join(dir, "uhttpd.crt"),
		KeyPath:  filepath.Join(dir, "uhttpd.key"),
	}
	destDER := Paths{
		CertPath: filepath.Join(dir, "out-der", "cert.pem"),
		KeyPath:  filepath.Join(dir, "out-der", "key.pem"),
	}
	if err := os.WriteFile(srcDER.CertPath, certDER, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(srcDER.KeyPath, keyDER, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CopyFromUHTTPD(destDER, srcDER); err != nil {
		t.Fatalf("CopyFromUHTTPD(DER) failed: %v", err)
	}

	// PEM chain preservation path.
	chainPEM := append(
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER}),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: otherCertDER})...,
	)
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	srcChain := Paths{
		CertPath: filepath.Join(dir, "chain.crt"),
		KeyPath:  filepath.Join(dir, "chain.key"),
	}
	destChain := Paths{
		CertPath: filepath.Join(dir, "out-chain", "cert.pem"),
		KeyPath:  filepath.Join(dir, "out-chain", "key.pem"),
	}
	if err := os.WriteFile(srcChain.CertPath, chainPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(srcChain.KeyPath, keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CopyFromUHTTPD(destChain, srcChain); err != nil {
		t.Fatalf("CopyFromUHTTPD(chain) failed: %v", err)
	}
	gotChain, err := os.ReadFile(destChain.CertPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotChain, chainPEM) {
		t.Fatal("PEM chain was not preserved verbatim")
	}

	// Mismatched pair must fail without creating destination files.
	srcBad := Paths{
		CertPath: filepath.Join(dir, "other.crt"),
		KeyPath:  srcDER.KeyPath,
	}
	destBad := Paths{
		CertPath: filepath.Join(dir, "out-bad", "cert.pem"),
		KeyPath:  filepath.Join(dir, "out-bad", "key.pem"),
	}
	if err := os.WriteFile(srcBad.CertPath, otherCertDER, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CopyFromUHTTPD(destBad, srcBad); err == nil {
		t.Fatal("expected error for mismatched cert/key pair")
	}
}

func TestResolvePaths(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	gotDefault := ResolvePaths(missing)
	if gotDefault.CertPath != paths.DefaultAPITLSCertPath || gotDefault.KeyPath != paths.DefaultAPITLSKeyPath {
		t.Fatalf("unexpected default paths: %+v", gotDefault)
	}

	jcConf := filepath.Join(dir, "justclash")
	if err := os.WriteFile(jcConf, []byte("config proxy 'proxy'\n  option api_tls_cert '/custom/c.pem'\n  option api_tls_key '/custom/k.pem'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gotCustom := ResolvePaths(jcConf)
	if gotCustom.CertPath != "/custom/c.pem" || gotCustom.KeyPath != "/custom/k.pem" {
		t.Fatalf("unexpected custom paths: %+v", gotCustom)
	}

	uhttpdConf := filepath.Join(dir, "uhttpd")
	if err := os.WriteFile(uhttpdConf, []byte("config uhttpd 'main'\n  option cert '/etc/custom.crt'\n  option key '/etc/custom.key'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gotUHTTPD := ResolveUHTTPDPaths(uhttpdConf)
	if gotUHTTPD.CertPath != "/etc/custom.crt" || gotUHTTPD.KeyPath != "/etc/custom.key" {
		t.Fatalf("unexpected uhttpd paths: %+v", gotUHTTPD)
	}
}

func makeSelfSignedDER(t *testing.T) (certDER, ecKeyDER []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "test"},
		NotBefore:    time.Now().UTC().Add(-time.Minute),
		NotAfter:     time.Now().UTC().Add(time.Hour),
	}
	certDER, err = x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ecKeyDER, err = x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return certDER, ecKeyDER
}
