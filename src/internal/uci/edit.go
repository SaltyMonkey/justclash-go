package uci

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

const maxEditAttempts = 100

var errReplaced = errors.New("uci file was replaced while waiting for lock")

// Edit reads path under an exclusive flock (matching libuci's commit lock), applies
// editFn, and atomically replaces the target file only if the formatted UCI output
// changed. Comments and file mtime are preserved on no-op edits. File mode and
// owner are preserved on writes, and symlinks are followed.
//
// Like libuci file writes, staged changes under /tmp/.uci are not merged into Edit,
// and comments/empty single options are dropped when the file is rewritten.
func Edit(path string, editFn func(cfg *Config) error) (bool, error) {
	for range maxEditAttempts {
		changed, err := editOnce(path, editFn)
		if !errors.Is(err, errReplaced) {
			return changed, err
		}
	}
	return false, fmt.Errorf("lock %q: file kept being replaced", path)
}

func editOnce(path string, editFn func(cfg *Config) error) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()

	if err := flockExclusive(f); err != nil {
		return false, fmt.Errorf("lock %q: %w", path, err)
	}
	info, err := f.Stat()
	if err != nil {
		return false, err
	}
	if !isSamePath(path, info) {
		return false, errReplaced
	}
	content, err := io.ReadAll(f)
	if err != nil {
		return false, err
	}
	cfg, err := Parse(content)
	if err != nil {
		return false, fmt.Errorf("parse %q: %w", path, err)
	}
	before, err := cfg.Format()
	if err != nil {
		return false, fmt.Errorf("format %q before edit: %w", path, err)
	}
	if err := editFn(cfg); err != nil {
		return false, err
	}
	after, err := cfg.Format()
	if err != nil {
		return false, fmt.Errorf("format %q after edit: %w", path, err)
	}
	if bytes.Equal(before, after) {
		return false, nil
	}

	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false, err
	}
	tmpPath, err := writeBeside(target, after, info)
	if err != nil {
		return false, err
	}
	if !isSamePath(path, info) {
		_ = os.Remove(tmpPath)
		return false, errReplaced
	}
	if err := os.Rename(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return false, err
	}
	return true, nil
}

func flockExclusive(f *os.File) error {
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if err != syscall.EINTR {
			return err
		}
	}
}

func isSamePath(path string, locked os.FileInfo) bool {
	cur, err := os.Stat(path)
	return err == nil && os.SameFile(locked, cur)
}

func writeBeside(target string, content []byte, like os.FileInfo) (string, error) {
	tmp, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+".edit-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if st, ok := like.Sys().(*syscall.Stat_t); ok {
		_ = tmp.Chown(int(st.Uid), int(st.Gid))
	}
	if err := tmp.Chmod(like.Mode().Perm()); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	success = true
	return tmpName, nil
}
