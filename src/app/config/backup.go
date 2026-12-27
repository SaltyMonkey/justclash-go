package config

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/SaltyMonkey/justclash-go/src/app/constants"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	fsutil "github.com/SaltyMonkey/justclash-go/src/internal/fsutil"
	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

const (
	backupEntryConfig    = "config/justclash"
	backupEntryUserRules = "justclash/user.rulesets.json"
	backupEntryUserBlock = "justclash/user.block.rulesets.json"
	backupDateLayout     = "20060102"
)

var invalidBackupSegmentPattern = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// DefaultBackupPath builds the default tar.gz backup path in paths.ConfigBackupDir.
func DefaultBackupPath(version string, now time.Time) string {
	return DefaultBackupPathInDir(paths.ConfigBackupDir, version, now)
}

// DefaultBackupPathInDir builds the versioned/dated tar.gz backup path inside dir.
func DefaultBackupPathInDir(dir, version string, now time.Time) string {
	if strings.TrimSpace(dir) == "" {
		dir = paths.ConfigBackupDir
	}
	ver := sanitizeBackupSegment(version)
	if ver == "" {
		ver = sanitizeBackupSegment(constants.Version)
	}
	date := now.Format(backupDateLayout)
	var name string
	if ver != "" {
		name = fmt.Sprintf("%s-%s-%s%s", paths.ConfigBackupPrefix, ver, date, paths.ConfigBackupExt)
	} else {
		name = fmt.Sprintf("%s-%s%s", paths.ConfigBackupPrefix, date, paths.ConfigBackupExt)
	}
	return filepath.Join(dir, name)
}

func sanitizeBackupSegment(s string) string {
	s = strings.TrimSpace(s)
	s = invalidBackupSegmentPattern.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

type backupFile struct {
	name string
	mod  time.Time
}

func listMatchingBackups(dir string) ([]backupFile, error) {
	if strings.TrimSpace(dir) == "" {
		dir = paths.ConfigBackupDir
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read backup directory %q: %w", dir, err)
	}
	legacyName := paths.ConfigBackupPrefix + paths.ConfigBackupExt
	datedPrefix := paths.ConfigBackupPrefix + "-"

	var files []backupFile
	for _, entry := range entries {
		name := entry.Name()
		if name != legacyName && (!strings.HasPrefix(name, datedPrefix) || !strings.HasSuffix(name, paths.ConfigBackupExt)) {
			continue
		}
		if !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		files = append(files, backupFile{name: name, mod: info.ModTime()})
	}
	slices.SortFunc(files, func(a, b backupFile) int {
		if !a.mod.Equal(b.mod) {
			if a.mod.After(b.mod) {
				return -1
			}
			return 1
		}
		return strings.Compare(b.name, a.name)
	})
	return files, nil
}

// FindLatestBackup returns the newest matching backup archive in dir (defaulting to paths.ConfigBackupDir).
// Matches both legacy "<prefix>.tar.gz" and dated "<prefix>-*.tar.gz" regular files.
func FindLatestBackup(dir string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		dir = paths.ConfigBackupDir
	}
	files, err := listMatchingBackups(dir)
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		return "", fmt.Errorf("no backup archives matching %s*%s found in %s", paths.ConfigBackupPrefix, paths.ConfigBackupExt, dir)
	}
	return filepath.Join(dir, files[0].name), nil
}

// PruneBackups deletes older matching regular backup archives in dir so at most keep remain.
// Passing keep <= 0 disables pruning.
func PruneBackups(dir string, keep int) (int, error) {
	if keep <= 0 {
		return 0, nil
	}
	if strings.TrimSpace(dir) == "" {
		dir = paths.ConfigBackupDir
	}
	files, err := listMatchingBackups(dir)
	if err != nil {
		return 0, err
	}
	if len(files) <= keep {
		return 0, nil
	}
	removed := 0
	for _, f := range files[keep:] {
		p := filepath.Join(dir, f.name)
		if err := os.Remove(p); err != nil {
			return removed, fmt.Errorf("remove old backup %q: %w", p, err)
		}
		removed++
	}
	return removed, nil
}

// BackupOptions configures target paths for Backup and Restore.
// Empty fields fall back to standard JustClash user config paths.
type BackupOptions struct {
	ConfigPath            string
	UserRulesetsFile      string
	UserBlockRulesetsFile string
}

type backupTarget struct {
	archiveName string
	diskPath    string
	required    bool
	isJSONArray bool
}

func resolveBackupTargets(opts BackupOptions) []backupTarget {
	cfgPath := opts.ConfigPath
	if cfgPath == "" {
		cfgPath = paths.ConfigPath
	}
	userRules := opts.UserRulesetsFile
	if userRules == "" {
		userRules = paths.UserRulesetsFile
	}
	userBlock := opts.UserBlockRulesetsFile
	if userBlock == "" {
		userBlock = paths.UserRulesetsBlocksFile
	}
	return []backupTarget{
		{archiveName: backupEntryConfig, diskPath: cfgPath, required: true},
		{archiveName: backupEntryUserRules, diskPath: userRules, isJSONArray: true},
		{archiveName: backupEntryUserBlock, diskPath: userBlock, isJSONArray: true},
	}
}

// Backup archives JustClash user configuration files (matching package conffiles)
// into a mode-0600 tar.gz file at archivePath (defaulting to DefaultBackupPath).
func Backup(archivePath string, opts BackupOptions) ([]string, error) {
	if strings.TrimSpace(archivePath) == "" {
		archivePath = DefaultBackupPath(constants.Version, time.Now())
	}
	targets := resolveBackupTargets(opts)

	if err := os.MkdirAll(filepath.Dir(archivePath), 0o700); err != nil {
		return nil, fmt.Errorf("create backup directory for %q: %w", archivePath, err)
	}

	var archived []string
	err := fsutil.WriteStreamAtomic(archivePath, fsutil.FileModePrivate, func(w io.Writer) error {
		gw := gzip.NewWriter(w)
		tw := tar.NewWriter(gw)
		for _, target := range targets {
			added, entryErr := writeBackupEntry(tw, target)
			if entryErr != nil {
				_ = tw.Close()
				_ = gw.Close()
				return entryErr
			}
			if added {
				archived = append(archived, target.archiveName)
			}
		}
		if err := tw.Close(); err != nil {
			_ = gw.Close()
			return fmt.Errorf("finalize tar archive: %w", err)
		}
		if err := gw.Close(); err != nil {
			return fmt.Errorf("finalize gzip archive: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("write backup archive %q: %w", archivePath, err)
	}
	return archived, nil
}

func writeBackupEntry(tw *tar.Writer, target backupTarget) (bool, error) {
	f, err := os.Open(target.diskPath)
	if err != nil {
		if !target.required && errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("read %q: %w", target.diskPath, err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return false, fmt.Errorf("stat %q: %w", target.diskPath, err)
	}
	hdr := &tar.Header{
		Name:    target.archiveName,
		Mode:    int64(fsutil.FileModePrivate),
		Size:    info.Size(),
		ModTime: time.Now(),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return false, fmt.Errorf("write archive header %q: %w", target.archiveName, err)
	}
	if _, err := io.CopyN(tw, f, info.Size()); err != nil {
		return false, fmt.Errorf("write archive entry %q: %w", target.archiveName, err)
	}
	return true, nil
}

// Restore validates a JustClash tar.gz backup archive (strict allowlist, no symlinks,
// UCI and JSON validation) and atomically restores user configuration files with mode 0600.
func Restore(archivePath string, opts BackupOptions) ([]string, error) {
	if strings.TrimSpace(archivePath) == "" {
		var err error
		archivePath, err = FindLatestBackup(paths.ConfigBackupDir)
		if err != nil {
			return nil, err
		}
	}
	targets := resolveBackupTargets(opts)
	byName := make(map[string]backupTarget, len(targets))
	for _, target := range targets {
		byName[target.archiveName] = target
	}

	f, err := os.Open(archivePath)
	if err != nil {
		return nil, fmt.Errorf("open backup archive %q: %w", archivePath, err)
	}
	defer f.Close()

	gr, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("read gzip archive %q: %w", archivePath, err)
	}
	defer gr.Close()

	tr := tar.NewReader(gr)
	payloads := make(map[string][]byte, len(targets))

	for {
		hdr, nextErr := tr.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			return nil, fmt.Errorf("read tar archive %q: %w", archivePath, nextErr)
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			return nil, fmt.Errorf("unsupported non-regular entry %q in backup archive", hdr.Name)
		}
		target, allowed := byName[hdr.Name]
		if !allowed {
			return nil, fmt.Errorf("unexpected entry %q in backup archive", hdr.Name)
		}
		if _, dup := payloads[hdr.Name]; dup {
			return nil, fmt.Errorf("duplicate entry %q in backup archive", hdr.Name)
		}
		data, err := io.ReadAll(io.LimitReader(tr, policy.MaxBackupEntryBytes+1))
		if err != nil {
			return nil, fmt.Errorf("read entry %q: %w", hdr.Name, err)
		}
		if len(data) > policy.MaxBackupEntryBytes {
			return nil, fmt.Errorf("entry %q exceeds %d bytes limit", hdr.Name, policy.MaxBackupEntryBytes)
		}
		if target.archiveName == backupEntryConfig {
			parsed, parseErr := uci.Parse(data)
			if parseErr != nil {
				return nil, fmt.Errorf("invalid UCI config in %q: %w", hdr.Name, parseErr)
			}
			if valErrs := Validate(parsed); len(valErrs) > 0 {
				return nil, fmt.Errorf("UCI validation failed for %q: %s", hdr.Name, strings.Join(valErrs, "; "))
			}
		} else if target.isJSONArray {
			items, decErr := jsonutil.Decode[[]*RulesetEntry](data)
			if decErr != nil {
				return nil, fmt.Errorf("invalid JSON array in %q: %w", hdr.Name, decErr)
			}
			if items == nil {
				return nil, fmt.Errorf("invalid JSON array in %q: expected JSON array, got null", hdr.Name)
			}
			for i, item := range items {
				if item == nil {
					return nil, fmt.Errorf("invalid JSON array in %q: entry %d is null", hdr.Name, i)
				}
			}
		}
		payloads[hdr.Name] = data
	}

	// TAR can stop at its end marker before gzip verifies the checksum and size.
	// Drain bounded padding before touching any restore destination.
	n, err := io.Copy(io.Discard, io.LimitReader(gr, policy.MaxBackupPaddingBytes+1))
	if err != nil {
		return nil, fmt.Errorf("verify gzip archive %q: %w", archivePath, err)
	}
	if n > policy.MaxBackupPaddingBytes {
		return nil, fmt.Errorf("backup archive %q exceeds trailing data limit", archivePath)
	}

	if _, hasConfig := payloads[backupEntryConfig]; !hasConfig {
		return nil, fmt.Errorf("backup archive %q is missing required %q entry", archivePath, backupEntryConfig)
	}

	type restoreSnapshot struct {
		path    string
		existed bool
		data    []byte
		mode    os.FileMode
	}
	var snapshots []restoreSnapshot
	for _, target := range targets {
		if _, ok := payloads[target.archiveName]; !ok {
			continue
		}
		snap := restoreSnapshot{path: target.diskPath}
		info, statErr := os.Stat(target.diskPath)
		if statErr == nil {
			prevData, readErr := os.ReadFile(target.diskPath)
			if readErr != nil {
				return nil, fmt.Errorf("read existing %q for rollback: %w", target.diskPath, readErr)
			}
			snap.existed = true
			snap.data = prevData
			snap.mode = info.Mode().Perm()
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return nil, fmt.Errorf("stat existing %q for rollback: %w", target.diskPath, statErr)
		}
		snapshots = append(snapshots, snap)
	}

	rollback := func(count int) error {
		var errs []error
		for i := count - 1; i >= 0; i-- {
			snap := snapshots[i]
			if snap.existed {
				if rbErr := fsutil.WriteFileAtomic(snap.path, snap.data, snap.mode); rbErr != nil {
					errs = append(errs, fmt.Errorf("rollback %q: %w", snap.path, rbErr))
				}
			} else if rbErr := os.Remove(snap.path); rbErr != nil && !errors.Is(rbErr, os.ErrNotExist) {
				errs = append(errs, fmt.Errorf("remove %q during rollback: %w", snap.path, rbErr))
			}
		}
		return errors.Join(errs...)
	}

	var restored []string
	idx := 0
	for _, target := range targets {
		data, ok := payloads[target.archiveName]
		if !ok {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target.diskPath), 0o755); err != nil {
			opErr := fmt.Errorf("create target directory for %q: %w", target.diskPath, err)
			if rbErr := rollback(idx); rbErr != nil {
				return nil, errors.Join(opErr, rbErr)
			}
			return nil, opErr
		}
		if err := fsutil.WriteFileAtomic(target.diskPath, data, fsutil.FileModePrivate); err != nil {
			opErr := fmt.Errorf("restore %q: %w", target.diskPath, err)
			if rbErr := rollback(idx); rbErr != nil {
				return nil, errors.Join(opErr, rbErr)
			}
			return nil, opErr
		}
		restored = append(restored, target.diskPath)
		idx++
	}
	return restored, nil
}
