package resources

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	httpclient "github.com/SaltyMonkey/justclash-go/src/internal/httpclient"
)

func TestCatalogBatch(t *testing.T) {
	dir := t.TempDir()
	targets := []Target{
		{Filename: "first", DestPath: filepath.Join(dir, "first")},
		{Filename: "second", DestPath: filepath.Join(dir, "second")},
	}
	cfg := httpclient.DefaultConfig()
	cfg.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return newResp(http.StatusOK, r.URL.Path), nil
	})
	client := httpclient.New(cfg)
	var updated []string
	run := func() error {
		updated = nil
		return UpdateAll(t.Context(), client, "https://"+t.Name(), targets, func(target Target) {
			updated = append(updated, target.Filename)
		})
	}
	if err := run(); err != nil || !slices.Equal(updated, []string{"first", "second"}) {
		t.Fatalf("initial update: %v, err=%v", updated, err)
	}
	before, err := os.Stat(targets[1].DestPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := run(); err != nil || len(updated) != 0 {
		t.Fatalf("unchanged update: %v, err=%v", updated, err)
	}
	if err := os.WriteFile(targets[0].DestPath, []byte("before"), dataFileMode); err != nil {
		t.Fatal(err)
	}
	rejected := errors.New("invalid catalog")
	targets[1].Validate = func(string) error { return rejected }
	if err := run(); !errors.Is(err, rejected) || len(updated) != 0 {
		t.Fatalf("expected rejection before publication, err=%v", err)
	}
	if data, err := os.ReadFile(targets[0].DestPath); err != nil || string(data) != "before" {
		t.Fatal("a later validation failure changed the first file")
	}
	targets[1].Validate = nil
	if err := run(); err != nil || !slices.Equal(updated, []string{"first"}) {
		t.Fatalf("single change: %v, err=%v", updated, err)
	}
	after, err := os.Stat(targets[1].DestPath)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("unchanged file was replaced")
	}
	if data, err := os.ReadFile(targets[0].DestPath); err != nil || string(data) != "/first" {
		t.Fatal("changed file was not installed")
	}
}

func TestCatalogRollback(t *testing.T) {
	dir := t.TempDir()
	var changes []*replacement
	for _, name := range []string{"existing", "new", "broken"} {
		src := filepath.Join(dir, name+".download")
		dst := filepath.Join(dir, name)
		if err := os.WriteFile(src, []byte("after"), dataFileMode); err != nil {
			t.Fatal(err)
		}
		if name == "existing" {
			if err := os.WriteFile(dst, []byte("before"), dataFileMode); err != nil {
				t.Fatal(err)
			}
		}
		file := stagedFile{Target: Target{Filename: name, DestPath: dst}, path: src}
		change, err := file.prepareReplacement()
		if err != nil || change == nil {
			t.Fatalf("prepare %s: %v", name, err)
		}
		defer change.cleanup()
		changes = append(changes, change)
	}
	if err := os.Remove(changes[2].next); err != nil {
		t.Fatal(err)
	}
	if changed, err := publish(changes); err == nil || changed {
		t.Fatalf("expected failed publication and rollback, changed=%t, err=%v", changed, err)
	}
	if data, err := os.ReadFile(changes[0].DestPath); err != nil || string(data) != "before" {
		t.Fatal("previous catalog was not restored")
	}
	if _, err := os.Stat(changes[1].DestPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("new catalog was not removed")
	}
}

func TestCanceledCatalogCommit(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	u := &Update{files: []stagedFile{{Target: Target{DestPath: filepath.Join(t.TempDir(), "missing")}}}}
	if changed, err := u.Commit(ctx, nil); changed || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled commit: changed=%t, err=%v", changed, err)
	}
}

func TestCatalogCommitWaitsForReader(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "catalog")
	lock, err := LockForRead(t.Context(), dest)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	u := &Update{files: []stagedFile{{Target: Target{DestPath: dest}}}}
	if changed, err := u.Commit(ctx, nil); changed || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("commit while reading: changed=%t, err=%v", changed, err)
	}
}
