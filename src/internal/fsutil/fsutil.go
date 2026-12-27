package fsutil

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

const (
	// FileModePrivate restricts file access to the owning user.
	FileModePrivate os.FileMode = 0o600

	// DirModePrivate restricts directory access to the owning user.
	DirModePrivate os.FileMode = 0o700
)

// WriteFileAtomic writes data to path via a sibling temp file.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	_, err := WriteReaderAtomic(path, bytes.NewReader(data), perm)
	return err
}

// WriteStreamAtomic streams data written by writeFn to path via a sibling temp file.
// On error, path is left unchanged.
func WriteStreamAtomic(path string, perm os.FileMode, writeFn func(io.Writer) error) error {
	return writeAtomic(path, perm, func(tmp *os.File) error {
		return writeFn(tmp)
	}, nil)
}

// WriteReaderAtomic streams r to path via a sibling temp file.
func WriteReaderAtomic(path string, r io.Reader, perm os.FileMode) (int64, error) {
	return WriteReaderAtomicValidated(path, r, perm, nil)
}

// WriteReaderAtomicValidated streams r to a sibling temp file, runs optional validate on the
// closed temp file path, and renames it into place only when validation succeeds.
func WriteReaderAtomicValidated(path string, r io.Reader, perm os.FileMode, validate func(string) error) (int64, error) {
	var written int64
	err := writeAtomic(path, perm, func(tmp *os.File) error {
		var err error
		written, err = io.Copy(tmp, r)
		if err != nil {
			return fmt.Errorf("write temp file %q: %w", tmp.Name(), err)
		}
		return nil
	}, validate)
	if err != nil {
		return 0, err
	}
	return written, nil
}

type atomicFile struct {
	*os.File
	committed bool
}

func (f *atomicFile) cleanup() {
	if f.committed {
		return
	}
	_ = f.Close()
	_ = os.Remove(f.Name())
}

func (f *atomicFile) commit(path string) error {
	if err := os.Rename(f.Name(), path); err != nil {
		return fmt.Errorf("rename %q to %q: %w", f.Name(), path, err)
	}
	f.committed = true
	return nil
}

func writeAtomic(path string, perm os.FileMode, writeFn func(*os.File) error, validate func(string) error) error {
	file, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("create temp file for %q: %w", path, err)
	}
	tmp := &atomicFile{File: file}
	defer tmp.cleanup()

	if err := writeFn(tmp.File); err != nil {
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		return fmt.Errorf("chmod temp file %q: %w", tmp.Name(), err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("sync temp file %q: %w", tmp.Name(), err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file %q: %w", tmp.Name(), err)
	}
	if validate != nil {
		if err := validate(tmp.Name()); err != nil {
			return err
		}
	}
	return tmp.commit(path)
}

// EnsureWorkdir verifies that path is a real directory owned by the current user
// (on Linux) with mode perm, recreating it if it is a symlink, non-directory, or wrong owner.
func EnsureWorkdir(path string, perm os.FileMode) error {
	info, err := os.Lstat(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("stat workdir %q: %w", path, err)
		}
		return recreateDir(path, perm)
	}

	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		if err := os.RemoveAll(path); err != nil {
			return fmt.Errorf("remove invalid workdir %q: %w", path, err)
		}
		return recreateDir(path, perm)
	}

	owned, err := isOwnedByCurrentUser(info)
	if err != nil {
		return fmt.Errorf("check owner of workdir %q: %w", path, err)
	}
	if !owned {
		if err := os.RemoveAll(path); err != nil {
			return fmt.Errorf("remove insecure workdir %q: %w", path, err)
		}
		return recreateDir(path, perm)
	}

	if err := os.Chmod(path, perm); err != nil {
		return fmt.Errorf("chmod workdir %q: %w", path, err)
	}
	return nil
}

func recreateDir(path string, perm os.FileMode) error {
	if err := os.MkdirAll(path, perm); err != nil {
		return fmt.Errorf("create workdir %q: %w", path, err)
	}
	if err := os.Chmod(path, perm); err != nil {
		return fmt.Errorf("chmod workdir %q: %w", path, err)
	}
	return nil
}

// EnsureSymlink ensures linkPath is a symlink pointing to targetPath.
// Existing symlinks with the same target are left untouched; any other entry is replaced.
func EnsureSymlink(linkPath, targetPath string) error {
	info, err := os.Lstat(linkPath)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			current, readErr := os.Readlink(linkPath)
			if readErr == nil && current == targetPath {
				return nil
			}
		}
		if err := os.RemoveAll(linkPath); err != nil {
			return fmt.Errorf("remove existing path %q: %w", linkPath, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat symlink path %q: %w", linkPath, err)
	}

	if err := os.Symlink(targetPath, linkPath); err != nil {
		return fmt.Errorf("create symlink %q -> %q: %w", linkPath, targetPath, err)
	}
	return nil
}

// RemoveSymlink removes path only if it is a symlink. Missing paths are ignored.
func RemoveSymlink(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("stat path %q: %w", path, err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return fmt.Errorf("refusing to remove non-symlink %q", path)
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove symlink %q: %w", path, err)
	}
	return nil
}

// EnsurePermissions sets perm on each given non-symlink path.
func EnsurePermissions(perm os.FileMode, paths ...string) error {
	for _, path := range paths {
		info, err := os.Lstat(path)
		if err != nil {
			return fmt.Errorf("stat %q: %w", path, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to chmod symlink %q", path)
		}
		if err := os.Chmod(path, perm); err != nil {
			return fmt.Errorf("chmod %q: %w", path, err)
		}
	}
	return nil
}

// MD5Bytes returns the lowercase hex MD5 digest of data.
func MD5Bytes(data []byte) string {
	sum := md5.Sum(data)
	return hex.EncodeToString(sum[:])
}

// MD5String returns the lowercase hex MD5 digest of s.
func MD5String(s string) string {
	return MD5Bytes([]byte(s))
}

// MD5File returns the lowercase hex MD5 digest of the file at path.
func MD5File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open %q for md5: %w", path, err)
	}
	defer f.Close()

	h := md5.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("hash %q with md5: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// SHA256Bytes returns the lowercase hex SHA-256 digest of data.
func SHA256Bytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// SHA256String returns the lowercase hex SHA-256 digest of s.
func SHA256String(s string) string {
	return SHA256Bytes([]byte(s))
}

// SHA256File returns the lowercase hex SHA-256 digest of the file at path.
func SHA256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open %q for sha256: %w", path, err)
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("hash %q with sha256: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func isOwnedByCurrentUser(info os.FileInfo) (bool, error) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false, fmt.Errorf("unexpected file stat type %T", info.Sys())
	}
	return stat.Uid == uint32(os.Getuid()), nil
}
