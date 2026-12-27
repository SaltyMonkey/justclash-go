package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	httpclient "github.com/SaltyMonkey/justclash-go/src/internal/httpclient"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func newResp(status int, body []byte) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     make(http.Header),
		Body:       io.NopCloser(bytes.NewReader(body)),
	}
}

func TestMetadataBodyLimits(t *testing.T) {
	cfg := httpclient.DefaultConfig()
	var size int
	cfg.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return newResp(http.StatusOK, make([]byte, size)), nil
	})
	client := httpclient.New(cfg)
	source := "https://" + t.Name() + "/version.txt"
	ctx := t.Context()
	size = 4097
	if _, err := fetchLatestVersion(ctx, client, source); !errors.Is(err, httpclient.ErrBodyTooLarge) {
		t.Fatalf("version metadata limit: %v", err)
	}
	size = (256 << 10) + 1
	if _, err := resolveExpectedSHA256(ctx, client, SourceConfig{SourceType: "custom"}, nil, source, "sample"); !errors.Is(err, httpclient.ErrBodyTooLarge) {
		t.Fatalf("checksums limit: %v", err)
	}
	if _, err := client.GetBytes(ctx, source, nil); err != nil {
		t.Fatal("request-specific limit changed the original client")
	}
	size = 10
	if _, err := withMetadataLimit(client.WithBodyLimit(9), policy.MaxReleaseBodyBytes).GetBytes(ctx, source, nil); !errors.Is(err, httpclient.ErrBodyTooLarge) {
		t.Fatal("request-specific limit relaxed a stricter client limit")
	}
	if policy.MaxReleaseBodyBytes != 8<<20 {
		t.Fatal("GitHub metadata limit changed")
	}
}

func TestDetectArchAndValidateVersion(t *testing.T) {
	cases := map[string]string{
		"x86_64":                   "amd64",
		"aarch64_cortex-a53":       "arm64",
		"mips_24kc":                "mips-softfloat",
		"mips_24kc_hardfloat":      "mips-hardfloat",
		"mipsel_24kc":              "mipsle-softfloat",
		"mipsel_24kc_hardfloat":    "mipsle-hardfloat",
		"arm_cortex-a7_neon-vfpv4": "armv7",
		"arm_arm1176jzf-s_vfp":     "armv6",
		"arm_mpcore":               "armv5",
		"riscv64_riscv64":          "riscv64",
		"loongarch64_generic":      "loong64-abi2",
	}
	for input, want := range cases {
		got, err := DetectArch(input)
		if err != nil || got != want {
			t.Errorf("DetectArch(%q) = %q, %v (want %q)", input, got, err, want)
		}
	}
	if _, err := DetectArch("sparc64"); err == nil {
		t.Fatal("expected error for unsupported arch")
	}

	for _, ok := range []string{"v1.19.10", "1.2.3", "alpha-abcd1234"} {
		if !ValidateVersion(ok) {
			t.Errorf("ValidateVersion(%q) = false, want true", ok)
		}
	}
	for _, bad := range []string{"", "../bad", "v1.2", "invalid version"} {
		if ValidateVersion(bad) {
			t.Errorf("ValidateVersion(%q) = true, want false", bad)
		}
	}
}

func TestParseChecksumEntry(t *testing.T) {
	sha := strings.Repeat("a", 64)
	content := sha + "  *./mihomo-linux-amd64-v1.19.10.gz\n"
	got, err := ParseChecksumEntry(content, "mihomo-linux-amd64-v1.19.10.gz")
	if err != nil || got != sha {
		t.Fatalf("ParseChecksumEntry = %q, %v", got, err)
	}
	if _, err := ParseChecksumEntry(content+content, "mihomo-linux-amd64-v1.19.10.gz"); err == nil {
		t.Fatal("expected error on duplicate checksum entries")
	}
}

func newTestCoreClient(archiveBytes []byte) *httpclient.Client {
	sum := sha256.Sum256(archiveBytes)
	digest := hex.EncodeToString(sum[:])

	cfg := httpclient.DefaultConfig()
	cfg.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/releases/version.txt":
			return newResp(http.StatusOK, []byte("v1.19.10\n")), nil
		case "/releases/checksums.txt":
			return newResp(http.StatusOK, []byte(digest+"  mihomo-linux-amd64-v1.19.10.gz\n")), nil
		case "/releases/mihomo-linux-amd64-v1.19.10.gz":
			return newResp(http.StatusOK, archiveBytes), nil
		default:
			return newResp(http.StatusNotFound, nil), nil
		}
	})
	return httpclient.New(cfg)
}

func TestUpdateCustomSourceAtomicInstall(t *testing.T) {
	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	wantBody := []byte("#!/bin/sh\necho Mihomo Meta v1.19.10 linux amd64\n")
	if _, err := gw.Write(wantBody); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	client := newTestCoreClient(gzBuf.Bytes())

	dir := t.TempDir()
	corePath := filepath.Join(dir, "mihomo")
	workdir := filepath.Join(dir, "work")
	src := SourceConfig{
		SourceType: "custom",
		CustomURL:  "https://example.test/releases",
	}

	res, updated, err := Update(context.Background(), client, src, workdir, corePath, "x86_64", true)
	if err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if !updated || res.Installed != constants.NoDataString || res.Available != "v1.19.10" {
		t.Fatalf("unexpected Update result: %+v updated=%v", res, updated)
	}
	info, err := os.Stat(corePath)
	if err != nil || info.Mode().Perm() != coreBinaryMode {
		t.Fatalf("unexpected installed binary stat: %v", err)
	}
	gotBody, err := os.ReadFile(corePath)
	if err != nil || !bytes.Equal(gotBody, wantBody) {
		t.Fatalf("unexpected installed binary contents: %v", err)
	}
}

func TestUpdateCustomSourceDirectInstall(t *testing.T) {
	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	wantBody := []byte("#!/bin/sh\necho Mihomo Meta v1.19.10 linux amd64\n")
	if _, err := gw.Write(wantBody); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	client := newTestCoreClient(gzBuf.Bytes())

	dir := t.TempDir()
	corePath := filepath.Join(dir, "mihomo")
	if err := os.WriteFile(corePath, []byte("old-binary"), coreBinaryMode); err != nil {
		t.Fatal(err)
	}
	workdir := filepath.Join(dir, "work")
	src := SourceConfig{
		SourceType: "custom",
		CustomURL:  "https://example.test/releases",
	}

	res, updated, err := Update(context.Background(), client, src, workdir, corePath, "x86_64", false)
	if err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if !updated || res.Available != "v1.19.10" {
		t.Fatalf("unexpected Update result: %+v updated=%v", res, updated)
	}
	info, err := os.Stat(corePath)
	if err != nil || info.Mode().Perm() != coreBinaryMode {
		t.Fatalf("unexpected installed binary stat: %v", err)
	}
	gotBody, err := os.ReadFile(corePath)
	if err != nil || !bytes.Equal(gotBody, wantBody) {
		t.Fatalf("unexpected installed binary contents: %v", err)
	}
}

func TestUpdateCustomSourceCorruptGzipKeepsExisting(t *testing.T) {
	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	if _, err := gw.Write([]byte("#!/bin/sh\necho Mihomo Meta v1.19.10 linux amd64\n")); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	truncated := gzBuf.Bytes()[:gzBuf.Len()-4]
	client := newTestCoreClient(truncated)

	dir := t.TempDir()
	corePath := filepath.Join(dir, "mihomo")
	oldBody := []byte("old-binary")
	if err := os.WriteFile(corePath, oldBody, coreBinaryMode); err != nil {
		t.Fatal(err)
	}
	workdir := filepath.Join(dir, "work")
	src := SourceConfig{
		SourceType: "custom",
		CustomURL:  "https://example.test/releases",
	}

	if _, updated, err := Update(context.Background(), client, src, workdir, corePath, "x86_64", false); err == nil || updated {
		t.Fatalf("expected error on corrupt gzip, got updated=%v err=%v", updated, err)
	}
	gotBody, err := os.ReadFile(corePath)
	if err != nil || !bytes.Equal(gotBody, oldBody) {
		t.Fatalf("expected existing binary to remain intact, got %q err=%v", gotBody, err)
	}
}

func TestParseVersionOutput(t *testing.T) {
	if got := ParseVersionOutput("Mihomo Meta v1.19.10 linux amd64\n"); got != "v1.19.10" {
		t.Fatalf("got %q", got)
	}
	if got := ParseVersionOutput("Mihomo Meta"); got != constants.NoDataString {
		t.Fatalf("got %q", got)
	}
}
