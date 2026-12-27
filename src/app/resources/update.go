package resources

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	fsutil "github.com/SaltyMonkey/justclash-go/src/internal/fsutil"
)

type stagedFile struct {
	Target
	path   string
	sha256 string // computed during download; validators are read-only
}

// Update holds a validated set in a private temporary directory.
type Update struct {
	dir   string
	files []stagedFile
}

func (u *Update) Close() error {
	return os.RemoveAll(u.dir)
}

// LockForRead keeps a CLI update from replacing catalogs during a daemon reload.
// The first catalog's directory is the common lock for the whole set.
func LockForRead(ctx context.Context, rulesetsFile string) (*os.File, error) {
	return lockCatalogDir(ctx, rulesetsFile, syscall.LOCK_SH)
}

func lockCatalogDir(ctx context.Context, first string, mode int) (*os.File, error) {
	dir, err := os.Open(filepath.Dir(first))
	if err != nil {
		return nil, err
	}
	for ctx.Err() == nil {
		err = syscall.Flock(int(dir.Fd()), mode|syscall.LOCK_NB)
		switch err {
		case nil:
			return dir, nil
		case syscall.EINTR:
			continue
		case syscall.EWOULDBLOCK:
			select {
			case <-ctx.Done():
			case <-time.After(50 * time.Millisecond):
			}
		default:
			dir.Close()
			return nil, fmt.Errorf("lock service data: %w", err)
		}
	}
	dir.Close()
	return nil, ctx.Err()
}

// Commit compares against the files present under the lock, not a pre-download snapshot.
func (u *Update) Commit(ctx context.Context, onUpdate func(Target)) (bool, error) {
	if len(u.files) == 0 || ctx.Err() != nil {
		return false, ctx.Err()
	}
	first := u.files[0].DestPath
	if err := os.MkdirAll(filepath.Dir(first), dataDirMode); err != nil {
		return false, err
	}
	lock, err := lockCatalogDir(ctx, first, syscall.LOCK_EX)
	if err != nil {
		return false, err
	}
	defer lock.Close()

	var changes []*replacement
	for _, file := range u.files {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		change, err := file.prepareReplacement()
		if err != nil {
			return false, fmt.Errorf("prepare %s: %w", file.Filename, err)
		}
		if change == nil {
			continue
		}
		defer change.cleanup()
		changes = append(changes, change)
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	changed, err := publish(changes)
	if err == nil && onUpdate != nil {
		for _, change := range changes {
			onUpdate(change.Target)
		}
	}
	return changed, err
}

type replacement struct {
	Target
	dir, next, previous string
	keepBackup          bool
}

func (change *replacement) cleanup() {
	if !change.keepBackup {
		os.RemoveAll(change.dir)
	}
}

func (file stagedFile) prepareReplacement() (*replacement, error) {
	current, err := fsutil.SHA256File(file.DestPath)
	exists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if exists {
		incoming := file.sha256
		if incoming == "" {
			incoming, err = fsutil.SHA256File(file.path)
			if err != nil {
				return nil, err
			}
		}
		if current == incoming {
			return nil, nil
		}
	}

	// Stage beside the destination: /tmp and /etc may be different filesystems.
	parent := filepath.Dir(file.DestPath)
	if err := os.MkdirAll(parent, dataDirMode); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(parent, ".update-*")
	if err != nil {
		return nil, err
	}
	change := &replacement{Target: file.Target, dir: dir, next: filepath.Join(dir, "next")}
	if err := copyCatalog(file.path, change.next); err != nil {
		change.cleanup()
		return nil, err
	}
	if exists {
		change.previous = filepath.Join(dir, "previous")
		if err := os.Link(file.DestPath, change.previous); err != nil {
			// Some overlay filesystems cannot hard-link the original.
			if err := copyCatalog(file.DestPath, change.previous); err != nil {
				change.cleanup()
				return nil, err
			}
		}
	}
	return change, nil
}

func copyCatalog(src, dst string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fsutil.WriteReaderAtomic(dst, f, dataFileMode)
	return err
}

// All writes and validation are complete. Keep the rename window short.
func publish(changes []*replacement) (bool, error) {
	for i, change := range changes {
		if err := os.Rename(change.next, change.DestPath); err != nil {
			rollbackErr := rollback(changes[:i])
			return rollbackErr != nil, errors.Join(err, rollbackErr)
		}
	}
	return len(changes) > 0, nil
}

func rollback(changes []*replacement) error {
	var errs []error
	for _, change := range changes {
		var err error
		if change.previous == "" {
			err = os.Remove(change.DestPath)
		} else {
			err = os.Rename(change.previous, change.DestPath)
			change.keepBackup = err != nil
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("roll back %s: %w", change.Filename, err))
		}
	}
	return errors.Join(errs...)
}
