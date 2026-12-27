package fsutil

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"testing/iotest"
)

func TestWriteAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	if err := WriteFileAtomic(path, []byte("first"), FileModePrivate); err != nil {
		t.Fatalf("WriteFileAtomic failed: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "first" {
		t.Fatalf("unexpected content: %q (err=%v)", got, err)
	}

	n, err := WriteReaderAtomic(path, bytes.NewBufferString("second"), FileModePrivate)
	if err != nil {
		t.Fatalf("WriteReaderAtomic failed: %v", err)
	}
	if n != 6 {
		t.Fatalf("written = %d, want 6", n)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "second" {
		t.Fatalf("unexpected overwritten content: %q (err=%v)", got, err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != FileModePrivate {
		t.Fatalf("mode = %o, want %o", info.Mode().Perm(), FileModePrivate)
	}
}

func TestWriteAtomicValidatedReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "target")
	if err := WriteFileAtomic(path, []byte("old"), FileModePrivate); err != nil {
		t.Fatal(err)
	}
	var validated string
	n, err := WriteReaderAtomicValidated(path, bytes.NewBufferString("new"), FileModePrivate, func(tmp string) error {
		validated = tmp
		return nil
	})
	if err != nil || n != 3 {
		t.Fatalf("write = (%d, %v), want (3, nil)", n, err)
	}
	if validated == "" || filepath.Dir(validated) != filepath.Dir(path) {
		t.Fatalf("expected validation of a sibling file, got %q", validated)
	}
	if _, err := os.Stat(validated); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected temporary file to be renamed, got %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "new" {
		t.Fatalf("unexpected replacement: %q, err=%v", got, err)
	}
}

func TestWriteAtomicFailures(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "target")
	if err := os.WriteFile(path, []byte("old"), FileModePrivate); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("injected failure")

	t.Run("stream", func(t *testing.T) {
		err := WriteStreamAtomic(path, FileModePrivate, func(w io.Writer) error {
			if _, err := io.WriteString(w, "partial"); err != nil {
				return err
			}
			return failure
		})
		if !errors.Is(err, failure) {
			t.Fatalf("unexpected stream error: %v", err)
		}
		assertOnlyOriginal(t, path)
	})

	t.Run("reader", func(t *testing.T) {
		r := io.MultiReader(bytes.NewBufferString("partial"), iotest.ErrReader(failure))
		n, err := WriteReaderAtomic(path, r, FileModePrivate)
		if n != 0 || !errors.Is(err, failure) {
			t.Fatalf("write = (%d, %v), want (0, %v)", n, err, failure)
		}
		assertOnlyOriginal(t, path)
	})

	t.Run("validation", func(t *testing.T) {
		n, err := WriteReaderAtomicValidated(path, bytes.NewBufferString("new"), FileModePrivate, func(tmp string) error {
			if got, err := os.ReadFile(tmp); err != nil || string(got) != "new" {
				t.Fatalf("invalid temporary contents: %q, err=%v", got, err)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != "old" {
				t.Fatalf("target changed before validation: %q, err=%v", got, err)
			}
			return failure
		})
		if n != 0 || !errors.Is(err, failure) {
			t.Fatalf("write = (%d, %v), want (0, %v)", n, err, failure)
		}
		assertOnlyOriginal(t, path)
	})
}

func assertOnlyOriginal(t *testing.T, path string) {
	t.Helper()
	if got, err := os.ReadFile(path); err != nil || string(got) != "old" {
		t.Fatalf("original file changed: %q, err=%v", got, err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected only the original file, got %v, err=%v", entries, err)
	}
}

func TestWriteAtomicRenameFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "directory")
	if err := os.Mkdir(path, DirModePrivate); err != nil {
		t.Fatal(err)
	}
	n, err := WriteReaderAtomic(path, bytes.NewBufferString("new"), FileModePrivate)
	var linkErr *os.LinkError
	if n != 0 || !errors.As(err, &linkErr) || linkErr.Op != "rename" {
		t.Fatalf("write = (%d, %v), want zero bytes and a rename error", n, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || !entries[0].IsDir() {
		t.Fatalf("expected only the original directory, got %v, err=%v", entries, err)
	}
}

func TestEnsureWorkdirAndPermissions(t *testing.T) {
	dir := t.TempDir()
	workdir := filepath.Join(dir, "work")

	if err := EnsureWorkdir(workdir, DirModePrivate); err != nil {
		t.Fatalf("EnsureWorkdir(create) failed: %v", err)
	}
	if err := EnsureWorkdir(workdir, DirModePrivate); err != nil {
		t.Fatalf("EnsureWorkdir(existing) failed: %v", err)
	}

	// Replace a regular file at workdir path with a real directory.
	fileAtWorkdir := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(fileAtWorkdir, []byte("x"), FileModePrivate); err != nil {
		t.Fatal(err)
	}
	if err := EnsureWorkdir(fileAtWorkdir, DirModePrivate); err != nil {
		t.Fatalf("EnsureWorkdir(replace file) failed: %v", err)
	}
	info, err := os.Stat(fileAtWorkdir)
	if err != nil || !info.IsDir() {
		t.Fatalf("expected directory at %q, err=%v", fileAtWorkdir, err)
	}

	cfg := filepath.Join(workdir, "secret.conf")
	if err := os.WriteFile(cfg, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := EnsurePermissions(FileModePrivate, cfg); err != nil {
		t.Fatalf("EnsurePermissions failed: %v", err)
	}
}

func TestSymlinks(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.Mkdir(target, DirModePrivate); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "rules")

	if err := EnsureSymlink(link, target); err != nil {
		t.Fatalf("EnsureSymlink failed: %v", err)
	}
	if err := EnsureSymlink(link, target); err != nil {
		t.Fatalf("EnsureSymlink should be idempotent: %v", err)
	}
	if err := EnsurePermissions(FileModePrivate, link); err == nil {
		t.Fatal("expected EnsurePermissions to reject symlink")
	}
	if err := RemoveSymlink(link); err != nil {
		t.Fatalf("RemoveSymlink failed: %v", err)
	}
	if err := RemoveSymlink(link); err != nil {
		t.Fatalf("RemoveSymlink(missing) should return nil, got: %v", err)
	}
	if err := RemoveSymlink(target); err == nil {
		t.Fatal("expected RemoveSymlink to reject non-symlink")
	}
	if _, err := os.Stat(target); errors.Is(err, os.ErrNotExist) {
		t.Fatal("target directory should still exist")
	}
}

func TestHashes(t *testing.T) {
	if got := MD5String(""); got != "d41d8cd98f00b204e9800998ecf8427e" {
		t.Fatalf("MD5String(\"\") = %q", got)
	}
	if got := SHA256String(""); got != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
		t.Fatalf("SHA256String(\"\") = %q", got)
	}

	const input = "justclash"
	file := filepath.Join(t.TempDir(), "data.txt")
	if err := os.WriteFile(file, []byte(input), FileModePrivate); err != nil {
		t.Fatal(err)
	}

	md5Str := MD5String(input)
	md5File, err := MD5File(file)
	if err != nil {
		t.Fatalf("MD5File failed: %v", err)
	}
	if md5Str != MD5Bytes([]byte(input)) || md5Str != md5File || len(md5Str) != 32 {
		t.Fatalf("MD5 mismatch: str=%q file=%q", md5Str, md5File)
	}

	shaStr := SHA256String(input)
	shaFile, err := SHA256File(file)
	if err != nil {
		t.Fatalf("SHA256File failed: %v", err)
	}
	if shaStr != SHA256Bytes([]byte(input)) || shaStr != shaFile || len(shaStr) != 64 {
		t.Fatalf("SHA256 mismatch: str=%q file=%q", shaStr, shaFile)
	}
}
