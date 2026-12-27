package workdir

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	fsutil "github.com/SaltyMonkey/justclash-go/src/internal/fsutil"
	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
)

// LayerHashes stores SHA-256 fingerprints of each independently reconciled subsystem.
type LayerHashes struct {
	DNS         string `json:"dns"`
	Routing     string `json:"routing"`
	Firewall    string `json:"firewall"`
	CoreProcess string `json:"core_process"`
}

// IPCIDRRuleset mirrors an active IP-CIDR ruleset stored in state.json for nftables and watcher setup.
type IPCIDRRuleset struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// State replaces legacy uci.hash and active_*.cache sidecar files with a single atomic snapshot.
type State struct {
	ConfigFingerprint string          `json:"config_fingerprint"`
	Layers            LayerHashes     `json:"layers"`
	StaticIPs         []string        `json:"static_ips,omitempty"`
	StaticSourceIPs   []string        `json:"static_source_ips,omitempty"`
	IPCIDRRulesets    []IPCIDRRuleset `json:"ipcidr_rulesets,omitempty"`
}

// Ensure creates or repairs workdirPath with mode 0700 owned by the current UID.
func Ensure(workdirPath string) error {
	return fsutil.EnsureWorkdir(workdirPath, fsutil.DirModePrivate)
}

// ApplyPersistentRules manages the symlink between workdirRulesPath and persistentRulesPath.
func ApplyPersistentRules(enabled bool, workdirRulesPath, persistentRulesPath string) error {
	info, err := os.Lstat(workdirRulesPath)
	isSymlink := err == nil && info.Mode()&os.ModeSymlink != 0
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat rules workdir %q: %w", workdirRulesPath, err)
	}

	if enabled {
		if isSymlink {
			target, readErr := os.Readlink(workdirRulesPath)
			if readErr == nil && target == persistentRulesPath {
				return os.MkdirAll(persistentRulesPath, 0o755)
			}
		}
		if err := os.MkdirAll(persistentRulesPath, 0o755); err != nil {
			return fmt.Errorf("create persistent rules dir %q: %w", persistentRulesPath, err)
		}
		return fsutil.EnsureSymlink(workdirRulesPath, persistentRulesPath)
	}

	if isSymlink {
		if err := os.RemoveAll(persistentRulesPath); err != nil {
			return fmt.Errorf("remove persistent rules dir %q: %w", persistentRulesPath, err)
		}
		if err := os.RemoveAll(workdirRulesPath); err != nil {
			return fmt.Errorf("remove rules symlink %q: %w", workdirRulesPath, err)
		}
	}
	return nil
}

// ApplyPersistentCache manages the symlink between workdirCachePath and persistentCachePath.
func ApplyPersistentCache(enabled bool, workdirCachePath, persistentCachePath string) error {
	info, err := os.Lstat(workdirCachePath)
	isSymlink := err == nil && info.Mode()&os.ModeSymlink != 0
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat cache path %q: %w", workdirCachePath, err)
	}

	if enabled {
		if isSymlink {
			target, readErr := os.Readlink(workdirCachePath)
			if readErr == nil && target == persistentCachePath {
				return os.MkdirAll(filepath.Dir(persistentCachePath), 0o755)
			}
		}
		if err := os.MkdirAll(filepath.Dir(persistentCachePath), 0o755); err != nil {
			return fmt.Errorf("create persistent cache dir for %q: %w", persistentCachePath, err)
		}
		return fsutil.EnsureSymlink(workdirCachePath, persistentCachePath)
	}

	if isSymlink {
		if err := os.Remove(persistentCachePath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove persistent cache file %q: %w", persistentCachePath, err)
		}
		if err := os.Remove(workdirCachePath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove cache symlink %q: %w", workdirCachePath, err)
		}
	}
	return nil
}

// ConfigFingerprint computes a SHA-256 fingerprint covering platform inputs and the
// presence and digests of extra files.
func ConfigFingerprint(configHash, controllerBindAddr string, extraFiles ...string) (string, error) {
	return ConfigFingerprintWithDigest(configHash, controllerBindAddr, fsutil.SHA256File, extraFiles...)
}

// ConfigFingerprintWithDigest allows a reconcile to reuse hashes of the files it parsed.
func ConfigFingerprintWithDigest(configHash, controllerBindAddr string, digestFile func(string) (string, error), extraFiles ...string) (string, error) {
	h := sha256.New()
	writePlatformFingerprint(h, configHash, controllerBindAddr)
	for _, path := range extraFiles {
		digest, err := digestFile(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				_, _ = fmt.Fprintf(h, "|file-missing=%s", path)
				continue
			}
			return "", err
		}
		_, _ = fmt.Fprintf(h, "|file-present=%s:%s", path, digest)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// HashValue computes a deterministic SHA-256 hex digest of v encoded as compact JSON.
func HashValue(v any) (string, error) {
	raw, err := jsonutil.MarshalCompact(v)
	if err != nil {
		return "", fmt.Errorf("hash value: %w", err)
	}
	return fsutil.SHA256Bytes(raw), nil
}

// LoadState decodes state.json from path.
func LoadState(path string) (*State, error) {
	st, err := jsonutil.DecodeFile[State](path)
	if err != nil {
		return nil, err
	}
	return &st, nil
}

// InvalidateState prevents later reloads from trusting a partially applied configuration.
func InvalidateState(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("invalidate runtime state: %w", err)
	}
	return nil
}

// SaveState atomically persists st as compact JSON with mode 0600.
func SaveState(path string, st *State) error {
	if st == nil {
		return errors.New("workdir state is nil")
	}
	raw, err := jsonutil.MarshalCompact(st)
	if err != nil {
		return fmt.Errorf("encode state %q: %w", path, err)
	}
	return fsutil.WriteFileAtomic(path, raw, fsutil.FileModePrivate)
}

// CanReuseConfig reports whether the existing generated config matches fingerprint and exists on disk.
func CanReuseConfig(st *State, configPath, fingerprint string) bool {
	if st == nil || fingerprint == "" || st.ConfigFingerprint != fingerprint {
		return false
	}
	info, err := os.Stat(configPath)
	return err == nil && !info.IsDir() && info.Size() > 0
}
