package core

import (
	"compress/gzip"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	"github.com/SaltyMonkey/justclash-go/src/app/downloads"
	fsutil "github.com/SaltyMonkey/justclash-go/src/internal/fsutil"
	httpclient "github.com/SaltyMonkey/justclash-go/src/internal/httpclient"
	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
	process "github.com/SaltyMonkey/justclash-go/src/internal/process"
)

const (
	alphaTagName   = "Prerelease-Alpha"
	coreBinaryMode = 0o755
)

var (
	versionPattern = regexp.MustCompile(`^(v?[0-9]+\.[0-9]+\.[0-9]+([._-][0-9A-Za-z]+)*|alpha-[0-9A-Za-z]+([._-][0-9A-Za-z]+)*)$`)

	// ErrNotInstalled is returned when the Mihomo binary is absent or not executable.
	ErrNotInstalled = errors.New("mihomo is not installed")
)

// SourceConfig defines where Mihomo releases are checked and downloaded from.
type SourceConfig struct {
	SourceType string
	CustomURL  string
	Channel    string
	Repository string
}

// CheckResult holds installed and available Mihomo versions.
type CheckResult struct {
	Installed string
	Available string
}

type githubRelease struct {
	TagName string        `json:"tag_name"`
	Assets  []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Digest             string `json:"digest"`
}

// ReadVersion executes "<corePath> -v" and returns the parsed version or constants.NoDataString.
func ReadVersion(ctx context.Context, corePath string) string {
	info, err := os.Stat(corePath)
	if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
		return constants.NoDataString
	}

	res, err := process.Run(ctx, process.RunSpec{
		Path:    corePath,
		Args:    []string{"-v"},
		Timeout: policy.VersionCmdTimeout,
	})
	if err != nil {
		return constants.NoDataString
	}
	return ParseVersionOutput(string(res.Stdout))
}

// ParseVersionOutput extracts the version token from "mihomo -v" output.
func ParseVersionOutput(output string) string {
	firstLine, _, _ := strings.Cut(strings.TrimSpace(output), "\n")
	fields := strings.Fields(firstLine)
	if len(fields) < 3 {
		return constants.NoDataString
	}
	return fields[2]
}

// RemoveBinary removes the installed Mihomo binary at corePath.
func RemoveBinary(corePath string) error {
	info, err := os.Stat(corePath)
	if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
		return ErrNotInstalled
	}
	if err := os.Remove(corePath); err != nil {
		return fmt.Errorf("remove mihomo binary %q: %w", corePath, err)
	}
	return nil
}

// ValidateVersion verifies that version matches the expected Mihomo release tag format.
func ValidateVersion(version string) bool {
	return len(version) > 0 && len(version) <= 64 && versionPattern.MatchString(version)
}

// ValidateConfig runs "<corePath> -t -d <workdirPath> -f <configPath>" with optional extra env vars
// (e.g. SAFE_PATHS) and rejects non-zero exit codes as well as "test failed" / "error" messages in output.
func ValidateConfig(ctx context.Context, corePath, workdirPath, configPath string, extraEnv ...string) error {
	res, err := process.Run(ctx, process.RunSpec{
		Path:          corePath,
		Args:          []string{"-t", "-d", workdirPath, "-f", configPath},
		Env:           extraEnv,
		Timeout:       policy.ValidateCmdTimeout,
		CombineOutput: true,
	})
	text := strings.TrimSpace(string(res.Stdout))
	lower := strings.ToLower(text)
	if err != nil || strings.Contains(lower, "test failed") || strings.Contains(lower, "error") {
		if text != "" {
			return fmt.Errorf("mihomo config validation failed: %s", text)
		}
		if err != nil {
			return fmt.Errorf("mihomo config validation failed: %w", err)
		}
		return errors.New("mihomo config validation failed")
	}
	return nil
}

// ValidateSHA256 verifies that digest is a 64-character hex SHA-256 string.
func ValidateSHA256(digest string) bool {
	if len(digest) != 64 {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

// Check resolves the latest available Mihomo version and compares it against the installed binary.
func Check(ctx context.Context, client *httpclient.Client, src SourceConfig, corePath string) (CheckResult, error) {
	if client == nil {
		client = downloads.NewClient()
		defer client.CloseIdleConnections()
	}
	versionURL, _, err := resolveVersionSource(ctx, client, src)
	if err != nil {
		return CheckResult{}, err
	}
	latest, err := fetchLatestVersion(ctx, client, versionURL)
	if err != nil {
		return CheckResult{}, err
	}
	return CheckResult{
		Installed: ReadVersion(ctx, corePath),
		Available: latest,
	}, nil
}

// Update downloads, verifies (SHA-256 + gzip), and installs a newer Mihomo binary.
// When atomic is true, the binary is written to a sibling temp file and renamed into place;
// otherwise the archive is verified first, the existing binary is removed to save flash space
// (and avoid ETXTBSY), and the new binary is written directly to corePath.
// Returns (result, updated, err).
func Update(ctx context.Context, client *httpclient.Client, src SourceConfig, workdir, corePath, platformArch string, atomic bool) (CheckResult, bool, error) {
	if client == nil {
		client = downloads.NewClient()
		defer client.CloseIdleConnections()
	}
	versionURL, release, err := resolveVersionSource(ctx, client, src)
	if err != nil {
		return CheckResult{}, false, err
	}
	latest, err := fetchLatestVersion(ctx, client, versionURL)
	if err != nil {
		return CheckResult{}, false, err
	}

	result := CheckResult{
		Installed: ReadVersion(ctx, corePath),
		Available: latest,
	}
	if result.Installed == result.Available {
		return result, false, nil
	}

	arch, err := DetectArch(platformArch)
	if err != nil {
		return result, false, err
	}

	assetName := fmt.Sprintf("mihomo-linux-%s-%s.gz", arch, latest)
	expectedSHA, err := resolveExpectedSHA256(ctx, client, src, release, versionURL, assetName)
	if err != nil {
		return result, false, err
	}

	if err := fsutil.EnsureWorkdir(workdir, fsutil.DirModePrivate); err != nil {
		return result, false, err
	}

	downloadClient := client.WithBodyLimit(policy.MaxCoreArchiveBytes)
	baseURL, _, _ := cutLastSlash(versionURL)
	downloadURL := baseURL + "/" + assetName
	if err := downloadAndInstall(ctx, downloadClient, downloadURL, workdir, corePath, expectedSHA, atomic); err != nil {
		return result, false, err
	}
	return result, true, nil
}

func resolveVersionSource(ctx context.Context, client *httpclient.Client, src SourceConfig) (string, *githubRelease, error) {
	if src.SourceType == "custom" {
		if len(src.CustomURL) < 8 || !strings.EqualFold(src.CustomURL[:8], "https://") {
			return "", nil, errors.New("custom core updates require an HTTPS source")
		}
		return strings.TrimRight(src.CustomURL, "/") + "/version.txt", nil, nil
	}

	rel, err := fetchGitHubRelease(ctx, client, src.Repository, src.Channel)
	if err != nil {
		return "", nil, err
	}
	asset, ok := findAsset(rel, "version.txt")
	if !ok || asset.BrowserDownloadURL == "" {
		return "", nil, errors.New("version.txt asset not found in GitHub release")
	}
	return asset.BrowserDownloadURL, rel, nil
}

func fetchGitHubRelease(ctx context.Context, client *httpclient.Client, repo, channel string) (*githubRelease, error) {
	if repo == "" {
		return nil, errors.New("github repository is not configured")
	}
	metaClient := withMetadataLimit(client, policy.MaxReleaseBodyBytes)

	if channel == "alpha" {
		apiURL := fmt.Sprintf("https://api.github.com/repos/%s/releases", repo)
		data, err := metaClient.GetBytes(ctx, apiURL, nil)
		if err != nil {
			return nil, fmt.Errorf("fetch GitHub releases: %w", err)
		}
		releases, err := jsonutil.Decode[[]githubRelease](data)
		if err != nil {
			return nil, fmt.Errorf("decode GitHub releases: %w", err)
		}
		for i := range releases {
			if releases[i].TagName == alphaTagName {
				return &releases[i], nil
			}
		}
		return nil, fmt.Errorf("release tag %q not found", alphaTagName)
	}

	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", repo)
	data, err := metaClient.GetBytes(ctx, apiURL, nil)
	if err != nil {
		return nil, fmt.Errorf("fetch latest GitHub release: %w", err)
	}
	rel, err := jsonutil.Decode[githubRelease](data)
	if err != nil {
		return nil, fmt.Errorf("decode latest GitHub release: %w", err)
	}
	return &rel, nil
}

func fetchLatestVersion(ctx context.Context, client *httpclient.Client, versionURL string) (string, error) {
	data, err := withMetadataLimit(client, policy.MaxVersionBodyBytes).GetBytes(ctx, versionURL, nil)
	if err != nil {
		return "", fmt.Errorf("download version metadata: %w", err)
	}
	firstLine, _, _ := strings.Cut(string(data), "\n")
	version := strings.TrimRight(firstLine, "\r")
	if !ValidateVersion(version) {
		return "", fmt.Errorf("invalid version metadata %q", version)
	}
	return version, nil
}

func resolveExpectedSHA256(ctx context.Context, client *httpclient.Client, src SourceConfig, release *githubRelease, versionURL, assetName string) (string, error) {
	if src.SourceType == "custom" {
		baseURL, _, _ := cutLastSlash(versionURL)
		data, err := withMetadataLimit(client, policy.MaxChecksumBodyBytes).GetBytes(ctx, baseURL+"/checksums.txt", nil)
		if err != nil {
			return "", fmt.Errorf("download checksums.txt: %w", err)
		}
		return ParseChecksumEntry(string(data), assetName)
	}

	asset, ok := findAsset(release, assetName)
	if !ok {
		return "", fmt.Errorf("release asset %q not found", assetName)
	}
	digest, found := strings.CutPrefix(asset.Digest, "sha256:")
	if !found || !ValidateSHA256(digest) {
		return "", fmt.Errorf("invalid SHA256 digest for asset %q", assetName)
	}
	return strings.ToLower(digest), nil
}

// ParseChecksumEntry selects the unique SHA-256 entry matching filename in checksums.txt.
func ParseChecksumEntry(content, filename string) (string, error) {
	var match string
	var count int

	for line := range strings.Lines(content) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		name = strings.TrimPrefix(name, "./")
		if name == filename {
			count++
			match = fields[0]
		}
	}

	if count != 1 {
		return "", fmt.Errorf("expected exactly 1 checksum entry for %q, found %d", filename, count)
	}
	if !ValidateSHA256(match) {
		return "", fmt.Errorf("invalid SHA256 checksum for %q", filename)
	}
	return strings.ToLower(match), nil
}

func downloadAndInstall(ctx context.Context, client *httpclient.Client, downloadURL, workdir, corePath, expectedSHA string, atomic bool) error {
	tmp, err := os.CreateTemp(workdir, "mihomo-*.gz")
	if err != nil {
		return fmt.Errorf("create temp archive file: %w", err)
	}
	archivePath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(archivePath)

	_, actualSHA, err := client.DownloadToFileSHA256(ctx, downloadURL, archivePath, fsutil.FileModePrivate, nil, nil)
	if err != nil {
		return fmt.Errorf("download mihomo archive: %w", err)
	}
	if actualSHA != expectedSHA {
		return fmt.Errorf("SHA256 mismatch: got %s, want %s", actualSHA, expectedSHA)
	}

	if atomic {
		archive, err := os.Open(archivePath)
		if err != nil {
			return fmt.Errorf("open verified archive: %w", err)
		}
		defer archive.Close()

		gzReader, err := gzip.NewReader(archive)
		if err != nil {
			return fmt.Errorf("invalid mihomo gzip archive: %w", err)
		}

		// Verify gzip trailer checksum before promoting via atomic rename.
		if _, err := fsutil.WriteReaderAtomic(corePath, newGzipVerifiedReader(gzReader), coreBinaryMode); err != nil {
			_ = gzReader.Close()
			return fmt.Errorf("install mihomo binary: %w", err)
		}
		return nil
	}

	if err := verifyGzipArchive(archivePath); err != nil {
		return err
	}
	// Unlink first to free flash space on small overlays and avoid ETXTBSY when overwriting a running binary.
	if err := os.Remove(corePath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove existing mihomo binary: %w", err)
	}
	if err := extractGzipDirect(archivePath, corePath, coreBinaryMode); err != nil {
		return fmt.Errorf("install mihomo binary: %w", err)
	}
	return nil
}

func verifyGzipArchive(archivePath string) error {
	archive, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("open verified archive: %w", err)
	}
	defer archive.Close()

	gzReader, err := gzip.NewReader(archive)
	if err != nil {
		return fmt.Errorf("invalid mihomo gzip archive: %w", err)
	}
	if _, err := io.Copy(io.Discard, newGzipVerifiedReader(gzReader)); err != nil {
		_ = gzReader.Close()
		return fmt.Errorf("verify gzip archive: %w", err)
	}
	return nil
}

func extractGzipDirect(archivePath, destPath string, perm os.FileMode) error {
	archive, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("open verified archive: %w", err)
	}
	defer archive.Close()

	gzReader, err := gzip.NewReader(archive)
	if err != nil {
		return fmt.Errorf("invalid mihomo gzip archive: %w", err)
	}

	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		_ = gzReader.Close()
		return fmt.Errorf("create %q: %w", destPath, err)
	}
	closed := false
	cleanup := true
	defer func() {
		if !closed {
			_ = out.Close()
		}
		if cleanup {
			_ = os.Remove(destPath)
		}
	}()

	if _, err := io.Copy(out, newGzipVerifiedReader(gzReader)); err != nil {
		_ = gzReader.Close()
		return fmt.Errorf("write %q: %w", destPath, err)
	}
	if err := out.Chmod(perm); err != nil {
		return fmt.Errorf("chmod %q: %w", destPath, err)
	}
	if err := out.Sync(); err != nil {
		return fmt.Errorf("sync %q: %w", destPath, err)
	}
	if err := out.Close(); err != nil {
		closed = true
		return fmt.Errorf("close %q: %w", destPath, err)
	}
	closed = true
	cleanup = false
	return nil
}

func findAsset(rel *githubRelease, name string) (githubAsset, bool) {
	if rel == nil {
		return githubAsset{}, false
	}
	for _, a := range rel.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return githubAsset{}, false
}

func cutLastSlash(s string) (before, after string, found bool) {
	idx := strings.LastIndexByte(s, '/')
	if idx < 0 {
		return s, "", false
	}
	return s[:idx], s[idx+1:], true
}

func withMetadataLimit(client *httpclient.Client, limit int64) *httpclient.Client {
	if client != nil {
		return client.WithBodyLimit(limit)
	}
	return downloads.NewClient().WithBodyLimit(limit)
}
