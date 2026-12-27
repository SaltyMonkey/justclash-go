package process

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"
)

func TestHelperProcess(t *testing.T) {
	if os.Getenv("JUSTCLASH_TEST_HELPER") != "1" {
		return
	}
	_, _ = os.Stdout.WriteString("helper-ready\n")
	if os.Getenv("JUSTCLASH_TEST_SLEEP") == "1" {
		time.Sleep(30 * time.Second)
	}
	os.Exit(0)
}

func TestStartWaitAndStop(t *testing.T) {
	var stdout bytes.Buffer
	r, err := Start(context.Background(), StartSpec{
		Path:   os.Args[0],
		Args:   []string{"-test.run=TestHelperProcess"},
		Env:    []string{"JUSTCLASH_TEST_HELPER=1"},
		Stdout: &stdout,
	})
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if r.PID() <= 0 {
		t.Fatalf("expected positive PID, got %d", r.PID())
	}
	if err := r.Wait(); err != nil {
		t.Fatalf("Wait failed: %v", err)
	}
	if !bytes.Contains(stdout.Bytes(), []byte("helper-ready")) {
		t.Fatalf("unexpected stdout: %q", stdout.String())
	}

	sleeping, err := Start(context.Background(), StartSpec{
		Path: os.Args[0],
		Args: []string{"-test.run=TestHelperProcess"},
		Env:  []string{"JUSTCLASH_TEST_HELPER=1", "JUSTCLASH_TEST_SLEEP=1"},
	})
	if err != nil {
		t.Fatalf("Start sleeping helper failed: %v", err)
	}
	if err := sleeping.Stop(context.Background(), 200*time.Millisecond); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if err := sleeping.Stop(context.Background(), 200*time.Millisecond); err != nil {
		t.Fatalf("second Stop should be idempotent, got: %v", err)
	}
}

func TestFindInEarlyFilters(t *testing.T) {
	root := t.TempDir()
	self := os.Getpid()
	for _, pid := range []int{self, self + 1, self + 2} {
		dir := filepath.Join(root, strconv.Itoa(pid))
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if pid != self+2 {
			if err := os.Symlink("sample (deleted)", filepath.Join(dir, "exe")); err != nil {
				t.Fatal(err)
			}
		}
		for file, data := range map[string]string{
			"stat": "1 (worker) S 0", "comm": "worker\n", "cmdline": "alias\x00run\x00",
		} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	q := Query{Exe: "sample", Name: "alias", CmdlineContains: "run", ExcludeSelf: true}
	got, err := FindIn(root, q)
	if err != nil || len(got) != 1 {
		t.Fatalf("matched %d processes, err=%v", len(got), err)
	}
	p := got[0]
	if p.PID != self+1 || p.State != 'S' || p.Name != "worker" || p.Exe != "sample" || !slices.Equal(p.Args, []string{"alias", "run"}) {
		t.Fatal("incomplete process info")
	}
	q.Exe = ""
	if got, err := FindIn(root, q); err != nil || len(got) != 2 {
		t.Fatal("name lookup must still work without an exe symlink")
	}
}

func TestFindInAndParsing(t *testing.T) {
	procRoot := t.TempDir()
	writeFakeProc := func(pid int, comm, cmdline, stat string) {
		dir := filepath.Join(procRoot, strconv.Itoa(pid))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "comm"), []byte(comm+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "cmdline"), []byte(cmdline), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "stat"), []byte(stat), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	writeFakeProc(101, "mihomo", "/usr/bin/mihomo\x00-d\x00/tmp/justclash\x00", "101 (mihomo) S 1 1 1")
	writeFakeProc(202, "mihomo", "/usr/bin/mihomo\x00-d\x00/tmp/justclash\x00", "202 (mihomo) Z 1 1 1")
	writeFakeProc(303, "other", "/bin/sh\x00-c\x00echo mihomo\x00", "303 (other (test)) S 1 1 1")

	byName, err := FindIn(procRoot, Query{Name: "mihomo"})
	if err != nil {
		t.Fatalf("FindIn by name failed: %v", err)
	}
	if len(byName) != 1 || byName[0].PID != 101 {
		t.Fatalf("unexpected FindIn by name result: %+v", byName)
	}
	if !slices.Equal(byName[0].Args, []string{"/usr/bin/mihomo", "-d", "/tmp/justclash"}) {
		t.Fatalf("unexpected parsed args: %+v", byName[0].Args)
	}

	byCmd, err := FindIn(procRoot, Query{CmdlineContains: "echo mihomo"})
	if err != nil {
		t.Fatalf("FindIn by cmdline failed: %v", err)
	}
	if len(byCmd) != 1 || byCmd[0].PID != 303 {
		t.Fatalf("unexpected FindIn by cmdline result: %+v", byCmd)
	}

	if got := parseProcStatState([]byte("303 (other (test)) R 1")); got != 'R' {
		t.Fatalf("parseProcStatState() = %q, want 'R'", got)
	}
	if got := cleanExePath("/usr/bin/mihomo (deleted)"); got != "/usr/bin/mihomo" {
		t.Fatalf("cleanExePath() = %q, want /usr/bin/mihomo", got)
	}
}

func TestMergeEnvUnsetsAndOverrides(t *testing.T) {
	base := []string{"PATH=/usr/bin", "GOMEMLIMIT=16MiB", "GOGC=50", "GOMAXPROCS=1"}
	got := mergeEnv(base, []string{"GOMEMLIMIT", "GOGC", "GOMAXPROCS"}, []string{"GOMEMLIMIT=off", "GOGC=100"})
	want := []string{"PATH=/usr/bin", "GOMEMLIMIT=off", "GOGC=100"}
	if !slices.Equal(got, want) {
		t.Fatalf("mergeEnv() = %v, want %v", got, want)
	}
}
