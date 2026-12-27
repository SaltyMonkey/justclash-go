package config

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	fsutil "github.com/SaltyMonkey/justclash-go/src/internal/fsutil"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

const apiPasswordPlaceholder = "__JUSTCLASH_GENERATE_API_PASSWORD__"

var (
	apiPasswordLinePattern    = regexp.MustCompile(`^[ \t]*option[ \t]+api_password([ \t]|$)`)
	apiPasswordReplacePattern = regexp.MustCompile(`^([ \t]*option[ \t]+api_password[ \t]+)'` + apiPasswordPlaceholder + `'[ \t]*$`)
)

// GenerateAPIPassword generates a 32-character base64 password from 24 random bytes.
func GenerateAPIPassword() (string, error) {
	var raw [24]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate random api password: %w", err)
	}
	return base64.StdEncoding.EncodeToString(raw[:]), nil
}

// ReplaceAPIPasswordPlaceholder replaces the single api_password placeholder line in content.
func ReplaceAPIPasswordPlaceholder(content, password string) (string, error) {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var optionCount int
	var replaced int

	for i, line := range lines {
		if apiPasswordLinePattern.MatchString(line) {
			optionCount++
		}
		if m := apiPasswordReplacePattern.FindStringSubmatch(line); m != nil {
			lines[i] = m[1] + "'" + password + "'"
			replaced++
		}
	}

	if optionCount != 1 {
		return "", fmt.Errorf("expected exactly 1 api_password option line, found %d", optionCount)
	}
	if replaced != 1 {
		return "", errors.New("api_password placeholder line not found")
	}

	out := strings.Join(lines, "\n")
	if strings.Contains(out, apiPasswordPlaceholder) {
		return "", errors.New("api_password placeholder remained after replacement")
	}
	return out, nil
}

// EnsureCredentials replaces the API password placeholder in configPath if present.
func EnsureCredentials(configPath string) error {
	_, err := readWithCredentials(configPath)
	return err
}

// LoadWithCredentials parses the exact bytes used for credential initialization.
func LoadWithCredentials(configPath string) (*uci.Config, error) {
	raw, err := readWithCredentials(configPath)
	if err != nil {
		return nil, fmt.Errorf("ensure API credentials: %w", err)
	}
	cfg, err := uci.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("parse UCI config: %w", err)
	}
	return cfg, nil
}

func readWithCredentials(configPath string) ([]byte, error) {
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", configPath, err)
	}
	content := string(raw)
	if !strings.Contains(content, apiPasswordPlaceholder) {
		return raw, nil
	}

	password, err := GenerateAPIPassword()
	if err != nil {
		return nil, err
	}
	updated, err := ReplaceAPIPasswordPlaceholder(content, password)
	if err != nil {
		return nil, err
	}
	raw = []byte(updated)
	return raw, fsutil.WriteFileAtomic(configPath, raw, fsutil.FileModePrivate)
}

// SecurePermissions enforces 0600 permissions on existing non-symlink config files.
func SecurePermissions(filePaths ...string) error {
	if len(filePaths) == 0 {
		filePaths = []string{
			paths.ConfigPath,
			paths.UserRulesetsFile,
			paths.UserRulesetsBlocksFile,
		}
	}

	for _, path := range filePaths {
		if path == "" {
			continue
		}
		info, err := os.Lstat(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("stat %q: %w", path, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			continue
		}
		if err := os.Chmod(path, fsutil.FileModePrivate); err != nil {
			return fmt.Errorf("chmod %q: %w", path, err)
		}
	}
	return nil
}

// Reset replaces configPath with defaultConfigPath using a fresh API password,
// backing up the previous config to backupPath if present.
// Returns backedUp=true when an existing config was saved to backupPath.
func Reset(defaultConfigPath, configPath, backupPath string) (backedUp bool, err error) {
	defaultRaw, err := os.ReadFile(defaultConfigPath)
	if err != nil {
		return false, fmt.Errorf("default configuration file unavailable (%q): %w", defaultConfigPath, err)
	}

	password, err := GenerateAPIPassword()
	if err != nil {
		return false, err
	}
	prepared, err := ReplaceAPIPasswordPlaceholder(string(defaultRaw), password)
	if err != nil {
		return false, fmt.Errorf("prepare default configuration: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		return false, fmt.Errorf("create config directory: %w", err)
	}

	if existingRaw, readErr := os.ReadFile(configPath); readErr == nil {
		if err := os.MkdirAll(filepath.Dir(backupPath), 0o755); err != nil {
			return false, fmt.Errorf("create backup directory: %w", err)
		}
		if err := fsutil.WriteFileAtomic(backupPath, existingRaw, fsutil.FileModePrivate); err != nil {
			return false, fmt.Errorf("back up current configuration to %q: %w", backupPath, err)
		}
		backedUp = true
	} else if !errors.Is(readErr, os.ErrNotExist) {
		return false, fmt.Errorf("read current configuration %q: %w", configPath, readErr)
	}

	if err := fsutil.WriteFileAtomic(configPath, []byte(prepared), fsutil.FileModePrivate); err != nil {
		return backedUp, fmt.Errorf("activate default configuration at %q: %w", configPath, err)
	}
	return backedUp, nil
}
