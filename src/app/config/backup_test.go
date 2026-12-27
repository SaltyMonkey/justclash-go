package config

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	fsutil "github.com/SaltyMonkey/justclash-go/src/internal/fsutil"
)

func writeTestArchive(t *testing.T, path string, entries []struct {
	name string
	body string
	typ  byte
}) {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for _, e := range entries {
		typ := e.typ
		if typ == 0 {
			typ = tar.TypeReg
		}
		hdr := &tar.Header{
			Name:     e.name,
			Typeflag: typ,
			Mode:     0o600,
			Size:     int64(len(e.body)),
		}
		if typ == tar.TypeSymlink {
			hdr.Size = 0
			hdr.Linkname = "/etc/passwd"
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if typ != tar.TypeSymlink {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestBackupAndRestoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "etc", "config", "justclash")
	rulesPath := filepath.Join(dir, "etc", "justclash", "user.rulesets.json")
	blockPath := filepath.Join(dir, "etc", "justclash", "user.block.rulesets.json")
	archivePath := filepath.Join(dir, "backup", "justclash-backup.tar.gz")

	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(rulesPath), 0o755); err != nil {
		t.Fatal(err)
	}

	origCfg := "config main 'settings'\n\toption ipv6_enabled '0'\n\nconfig proxy 'proxy'\n\toption tproxy_port '7893'\n"
	origRules := `[{"id":"custom","name":"Custom","type":"domain","format":"mrs","url":"https://example.com/a.mrs"}]`
	if err := os.WriteFile(cfgPath, []byte(origCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rulesPath, []byte(origRules), 0o600); err != nil {
		t.Fatal(err)
	}
	// Leave blockPath absent to verify optional user JSON files are skipped cleanly.

	opts := BackupOptions{
		ConfigPath:            cfgPath,
		UserRulesetsFile:      rulesPath,
		UserBlockRulesetsFile: blockPath,
	}

	archived, err := Backup(archivePath, opts)
	if err != nil {
		t.Fatalf("Backup failed: %v", err)
	}
	if !slices.Equal(archived, []string{backupEntryConfig, backupEntryUserRules}) {
		t.Fatalf("archived = %v", archived)
	}
	if info, err := os.Stat(archivePath); err != nil || info.Mode().Perm() != fsutil.FileModePrivate {
		t.Fatalf("expected backup mode 0600, got info=%v err=%v", info, err)
	}

	// Mutate live files before restore.
	if err := os.WriteFile(cfgPath, []byte("mutated"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(rulesPath); err != nil {
		t.Fatal(err)
	}

	restored, err := Restore(archivePath, opts)
	if err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !slices.Equal(restored, []string{cfgPath, rulesPath}) {
		t.Fatalf("restored = %v", restored)
	}
	if got, _ := os.ReadFile(cfgPath); string(got) != origCfg {
		t.Fatalf("restored config mismatch: %q", got)
	}
	if got, _ := os.ReadFile(rulesPath); string(got) != origRules {
		t.Fatalf("restored rules mismatch: %q", got)
	}
	if info, err := os.Stat(cfgPath); err != nil || info.Mode().Perm() != fsutil.FileModePrivate {
		t.Fatalf("expected restored config mode 0600, got %v err=%v", info, err)
	}
}

func TestBackupMissingRequiredLeavesNoArchiveOrTempFile(t *testing.T) {
	dir := t.TempDir()
	backupDir := filepath.Join(dir, "backups")
	archivePath := filepath.Join(backupDir, "justclash-backup.tar.gz")
	_, err := Backup(archivePath, BackupOptions{
		ConfigPath:            filepath.Join(dir, "missing-config"),
		UserRulesetsFile:      filepath.Join(dir, "missing-rules.json"),
		UserBlockRulesetsFile: filepath.Join(dir, "missing-block.json"),
	})
	if err == nil {
		t.Fatalf("expected Backup to fail when required config is missing")
	}
	entries, readErr := os.ReadDir(backupDir)
	if readErr != nil {
		t.Fatalf("ReadDir(%q) failed: %v", backupDir, readErr)
	}
	if len(entries) != 0 {
		t.Fatalf("expected no archive or temp files after failed backup, found %v", entries)
	}
}

func TestRestoreVerifiesGzipTrailer(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "backup.tar.gz")
	opts := BackupOptions{ConfigPath: filepath.Join(dir, "config"), UserRulesetsFile: filepath.Join(dir, "rules"), UserBlockRulesetsFile: filepath.Join(dir, "blocks")}
	const config = "config main 'settings'\n\toption ipv6_enabled '1'\n\nconfig proxy 'proxy'\n"
	writeTestArchive(t, path, []struct {
		name string
		body string
		typ  byte
	}{{name: backupEntryConfig, body: config}})
	archive, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	corrupt := bytes.Clone(archive)
	corrupt[len(corrupt)-8] ^= 1 // First byte of the gzip CRC32, after the TAR end marker.
	for _, tc := range []struct {
		name string
		data []byte
		want error
	}{
		{"checksum", corrupt, gzip.ErrChecksum},
		{"truncated", archive[:len(archive)-1], io.ErrUnexpectedEOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, tc.data, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := Restore(path, opts); !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
			if _, err := os.Stat(opts.ConfigPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("restore touched the destination before gzip verification")
			}
		})
	}
}

func TestRestoreRejectsUnsafeAndInvalidArchives(t *testing.T) {
	dir := t.TempDir()
	opts := BackupOptions{
		ConfigPath:            filepath.Join(dir, "justclash"),
		UserRulesetsFile:      filepath.Join(dir, "user.rulesets.json"),
		UserBlockRulesetsFile: filepath.Join(dir, "user.block.rulesets.json"),
	}
	validCfg := "config main 'settings'\n\nconfig proxy 'proxy'\n"

	cases := []struct {
		name    string
		entries []struct {
			name string
			body string
			typ  byte
		}
		wantErr string
	}{
		{
			name: "unexpected path",
			entries: []struct {
				name string
				body string
				typ  byte
			}{
				{name: "../evil", body: "x"},
			},
			wantErr: "unexpected entry",
		},
		{
			name: "symlink",
			entries: []struct {
				name string
				body string
				typ  byte
			}{
				{name: backupEntryConfig, typ: tar.TypeSymlink},
			},
			wantErr: "non-regular entry",
		},
		{
			name: "missing config",
			entries: []struct {
				name string
				body string
				typ  byte
			}{
				{name: backupEntryUserRules, body: "[]"},
			},
			wantErr: "missing required",
		},
		{
			name: "invalid uci",
			entries: []struct {
				name string
				body string
				typ  byte
			}{
				{name: backupEntryConfig, body: "config main 'settings'\n"},
			},
			wantErr: "UCI validation failed",
		},
		{
			name: "invalid user json",
			entries: []struct {
				name string
				body string
				typ  byte
			}{
				{name: backupEntryConfig, body: validCfg},
				{name: backupEntryUserRules, body: "{not-an-array}"},
			},
			wantErr: "invalid JSON array",
		},
		{
			name: "null user json",
			entries: []struct {
				name string
				body string
				typ  byte
			}{
				{name: backupEntryConfig, body: validCfg},
				{name: backupEntryUserRules, body: "null"},
			},
			wantErr: "expected JSON array, got null",
		},
		{
			name: "null element in user json",
			entries: []struct {
				name string
				body string
				typ  byte
			}{
				{name: backupEntryConfig, body: validCfg},
				{name: backupEntryUserRules, body: "[null]"},
			},
			wantErr: "entry 0 is null",
		},
		{
			name: "scalar element in user json",
			entries: []struct {
				name string
				body string
				typ  byte
			}{
				{name: backupEntryConfig, body: validCfg},
				{name: backupEntryUserRules, body: "[123]"},
			},
			wantErr: "invalid JSON array",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, strings.ReplaceAll(tc.name, " ", "_")+".tar.gz")
			writeTestArchive(t, path, tc.entries)
			if _, err := Restore(path, opts); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Restore() err = %v, want substring %q", err, tc.wantErr)
			}
			if _, err := os.Stat(opts.ConfigPath); !os.IsNotExist(err) {
				t.Fatalf("target config should not have been written on failed restore")
			}
		})
	}
}

func TestDefaultBackupPathAndFindLatestBackup(t *testing.T) {
	fixed := time.Date(2026, time.December, 20, 22, 52, 0, 0, time.UTC)

	got := DefaultBackupPath("0.180.0_rc1", fixed)
	want := filepath.Join(paths.ConfigBackupDir, "justclash-backup-0.180.0_rc1-20261220.tar.gz")
	if got != want {
		t.Fatalf("DefaultBackupPath() = %q, want %q", got, want)
	}

	gotSanitized := DefaultBackupPath("1.0/rc 1", fixed)
	wantSanitized := filepath.Join(paths.ConfigBackupDir, "justclash-backup-1.0-rc-1-20261220.tar.gz")
	if gotSanitized != wantSanitized {
		t.Fatalf("DefaultBackupPath(sanitized) = %q, want %q", gotSanitized, wantSanitized)
	}

	dir := t.TempDir()
	if _, err := FindLatestBackup(dir); err == nil {
		t.Fatalf("expected error on empty dir")
	}

	// Non-matching file and directory should be ignored.
	if err := os.WriteFile(filepath.Join(dir, "other.tar.gz"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "justclash-backup-dir.tar.gz"), 0o700); err != nil {
		t.Fatal(err)
	}

	legacy := filepath.Join(dir, "justclash-backup.tar.gz")
	older := filepath.Join(dir, "justclash-backup-0.179.0-20261219.tar.gz")
	newer := filepath.Join(dir, "justclash-backup-0.180.0_rc1-20261220.tar.gz")
	for _, p := range []string{legacy, older, newer} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chtimes(legacy, fixed.Add(-2*time.Hour), fixed.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(older, fixed.Add(-time.Hour), fixed.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(newer, fixed, fixed); err != nil {
		t.Fatal(err)
	}

	latest, err := FindLatestBackup(dir)
	if err != nil {
		t.Fatalf("FindLatestBackup() unexpected error: %v", err)
	}
	if latest != newer {
		t.Fatalf("FindLatestBackup() = %q, want %q", latest, newer)
	}

	if gotDir := DefaultBackupPathInDir(dir, "0.180.0_rc1", fixed); gotDir != newer {
		t.Fatalf("DefaultBackupPathInDir() = %q, want %q", gotDir, newer)
	}
	removed, err := PruneBackups(dir, 2)
	if err != nil || removed != 1 {
		t.Fatalf("PruneBackups(2) = (%d, %v), want (1, nil)", removed, err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("expected oldest backup %q to be pruned", legacy)
	}
	for _, keepPath := range []string{older, newer, filepath.Join(dir, "other.tar.gz")} {
		if _, err := os.Stat(keepPath); err != nil {
			t.Fatalf("expected %q to remain: %v", keepPath, err)
		}
	}
}

func TestRestoreRollsBackOnPartialFailure(t *testing.T) {
	dir := t.TempDir()
	archivePath := filepath.Join(dir, "backup.tar.gz")
	newCfg := "config main 'settings'\n\toption ipv6_enabled '1'\n\nconfig proxy 'proxy'\n"
	writeTestArchive(t, archivePath, []struct {
		name string
		body string
		typ  byte
	}{
		{name: backupEntryConfig, body: newCfg},
		{name: backupEntryUserRules, body: "[]"},
	})

	// Use a dangling symlink so os.Stat returns ENOENT during snapshot collection,
	// letting Restore write opts.ConfigPath first and then fail in os.MkdirAll so rollback() runs.
	blocker := filepath.Join(dir, "blocker")
	if err := os.Symlink(filepath.Join(dir, "nonexistent-dir"), blocker); err != nil {
		t.Fatal(err)
	}
	opts := BackupOptions{
		ConfigPath:            filepath.Join(dir, "etc", "config", "justclash"),
		UserRulesetsFile:      filepath.Join(blocker, "user.rulesets.json"),
		UserBlockRulesetsFile: filepath.Join(dir, "etc", "justclash", "user.block.rulesets.json"),
	}

	// Case 1: existing config is restored with its original bytes and mode.
	origCfg := "config main 'settings'\n\toption ipv6_enabled '0'\n\nconfig proxy 'proxy'\n"
	if err := os.MkdirAll(filepath.Dir(opts.ConfigPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(opts.ConfigPath, []byte(origCfg), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(archivePath, opts); err == nil || !strings.Contains(err.Error(), "create target directory") {
		t.Fatalf("expected Restore to fail in os.MkdirAll after writing config, got: %v", err)
	}
	if got, err := os.ReadFile(opts.ConfigPath); err != nil || string(got) != origCfg {
		t.Fatalf("config was not rolled back: got=%q err=%v", got, err)
	}
	if info, err := os.Stat(opts.ConfigPath); err != nil || info.Mode().Perm() != 0o640 {
		t.Fatalf("config mode was not preserved on rollback: info=%v err=%v", info, err)
	}

	// Case 2: newly created config is removed on rollback.
	if err := os.Remove(opts.ConfigPath); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(archivePath, opts); err == nil || !strings.Contains(err.Error(), "create target directory") {
		t.Fatalf("expected Restore to fail in os.MkdirAll after creating config, got: %v", err)
	}
	if _, err := os.Stat(opts.ConfigPath); !os.IsNotExist(err) {
		t.Fatalf("newly created config was not removed on rollback: err=%v", err)
	}
}
