package logging

import (
	"bytes"
	"errors"
	"log/syslog"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type recordedEntry struct {
	level Level
	msg   string
}

type fakeSink struct {
	mu      sync.Mutex
	entries []recordedEntry
}

func (f *fakeSink) Write(level Level, msg string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.entries = append(f.entries, recordedEntry{level: level, msg: msg})
	return nil
}

func (f *fakeSink) Close() error { return nil }

func TestSyslogInitialConnectionFailure(t *testing.T) {
	unavailable := errors.New("unavailable")
	attempts := 0
	sink := &syslogSink{open: func() (*syslog.Writer, error) {
		attempts++
		return nil, unavailable
	}}
	for i := 1; i <= 2; i++ {
		if err := sink.Write(LevelInfo, "sample"); !errors.Is(err, unavailable) || attempts != i {
			t.Fatalf("write %d: attempts=%d, err=%v", i, attempts, err)
		}
	}
}

func TestLoggerProcdAndConsoleModes(t *testing.T) {
	fixedTime := time.Date(2026, 12, 20, 13, 55, 0, 0, time.UTC)

	sink := &fakeSink{}
	var console bytes.Buffer
	procdLogger := New(Options{
		Syslog:  sink,
		Console: &console,
		Procd:   true,
		Now:     func() time.Time { return fixedTime },
	})
	procdLogger.Info("started")
	if console.Len() != 0 {
		t.Fatalf("expected no console output in procd mode, got %q", console.String())
	}
	if len(sink.entries) != 1 || sink.entries[0].level != LevelInfo || sink.entries[0].msg != "started" {
		t.Fatalf("unexpected sink entries: %+v", sink.entries)
	}

	sink2 := &fakeSink{}
	var console2 bytes.Buffer
	ttyLogger := New(Options{
		Syslog:  sink2,
		Console: &console2,
		Procd:   false,
		Color:   false,
		Now:     func() time.Time { return fixedTime },
	})
	ttyLogger.Warn("careful")
	want := "2026-12-20 13:55:00 warning: careful\n"
	if console2.String() != want {
		t.Fatalf("console = %q, want %q", console2.String(), want)
	}
}

func TestParseMihomoLine(t *testing.T) {
	tests := []struct {
		name  string
		input string
		wantL Level
		wantM string
		wantO bool
	}{
		{"empty", "   \r\n", LevelInfo, "", false},
		{"tls noise", `level=error msg="http: TLS handshake error from 1.2.3.4:1234"`, LevelInfo, "", false},
		{"logfmt quoted", `time="2026-01-01" level=warning msg="retrying \"node\"" extra=1`, LevelWarn, `mihomo: retrying "node"`, true},
		{"logfmt unquoted", `level=debug msg=connected`, LevelDebug, "mihomo: connected", true},
		{"bracket error", `ERRO[0042] failed to dial`, LevelError, "mihomo: failed to dial", true},
		{"bracket info", `INFO[0001] initial config loaded`, LevelInfo, "mihomo: initial config loaded", true},
		{"fallback warn", `something warning happened`, LevelWarn, "mihomo: something warning happened", true},
		{"fallback erro bracket beats warn", `ERRO[0001 warning threshold exceeded`, LevelError, "mihomo: ERRO[0001 warning threshold exceeded", true},
		{"fallback erro space beats warn", `ERRO warning threshold exceeded`, LevelError, "mihomo: ERRO warning threshold exceeded", true},
		{"fallback erro substring ignored", `interrogate ferro`, LevelInfo, "mihomo: interrogate ferro", true},
		{"fallback info", `plain output line`, LevelInfo, "mihomo: plain output line", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lvl, msg, ok := ParseMihomoLine(tc.input, 1024)
			if ok != tc.wantO || lvl != tc.wantL || msg != tc.wantM {
				t.Fatalf("ParseMihomoLine(%q) = (%v, %q, %v), want (%v, %q, %v)", tc.input, lvl, msg, ok, tc.wantL, tc.wantM, tc.wantO)
			}
		})
	}
}

func TestPipeMihomoLogsHandlesOversizedLine(t *testing.T) {
	sink := &fakeSink{}
	logger := New(Options{
		Syslog:       sink,
		Procd:        true,
		MaxLineBytes: 64,
	})

	huge := `INFO[0001] ` + strings.Repeat("a", 128*1024) + "\nWARN[0002] next line\n"
	logger.PipeMihomoLogs(strings.NewReader(huge))

	if len(sink.entries) != 2 {
		t.Fatalf("expected 2 entries, got %d: %+v", len(sink.entries), sink.entries)
	}
	if !strings.HasSuffix(sink.entries[0].msg, "...") {
		t.Fatalf("expected oversized line truncated with ..., got %q", sink.entries[0].msg)
	}
	if sink.entries[1].level != LevelWarn || sink.entries[1].msg != "mihomo: next line" {
		t.Fatalf("unexpected second entry: %+v", sink.entries[1])
	}
}

func TestPipeMihomoLogsLineBoundaries(t *testing.T) {
	const limit = 5000
	sink := &fakeSink{}
	logger := New(Options{Procd: true, Syslog: sink, MaxLineBytes: limit})
	full := strings.Repeat("x", limit-1)
	long := strings.Repeat("y", limit*3)
	logger.PipeMihomoLogs(strings.NewReader(full + "\n" + long + "\nnext\r\n" + full))

	want := []string{full, long[:limit] + "...", "next", full}
	if len(sink.entries) != len(want) {
		t.Fatalf("got %d entries, want %d", len(sink.entries), len(want))
	}
	for i, entry := range sink.entries {
		if entry.msg != "mihomo: "+want[i] {
			t.Errorf("unexpected message at index %d", i)
		}
	}
}

func TestPipeMihomoLogsExactLimitWithCRLF(t *testing.T) {
	const limit = 64
	sink := &fakeSink{}
	logger := New(Options{Procd: true, Syslog: sink, MaxLineBytes: limit})

	near := strings.Repeat("a", limit-1)
	exact := strings.Repeat("b", limit)
	over := strings.Repeat("c", limit+1)
	logger.PipeMihomoLogs(strings.NewReader(near + "\r\n" + exact + "\r\n" + over + "\r\n"))

	want := []string{near, exact, over[:limit] + "..."}
	if len(sink.entries) != len(want) {
		t.Fatalf("got %d entries, want %d", len(sink.entries), len(want))
	}
	for i, entry := range sink.entries {
		if entry.msg != "mihomo: "+want[i] {
			t.Fatalf("entry[%d] = %q, want %q", i, entry.msg, "mihomo: "+want[i])
		}
	}
}

func BenchmarkPipeMihomoLogs(b *testing.B) {
	logger := New(Options{Procd: true})
	for _, size := range []int{80, 6000} {
		data := strings.Repeat(strings.Repeat("x", size)+"\n", 100)
		b.Run(strconv.Itoa(size), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				logger.PipeMihomoLogs(strings.NewReader(data))
			}
		})
	}
}

func TestMihomoWriterStreamsAndCloses(t *testing.T) {
	sink := &fakeSink{}
	logger := New(Options{Syslog: sink, Procd: true})

	w, done := logger.MihomoWriter()
	if _, err := w.Write([]byte("INFO[0001] ready\n")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	<-done

	if len(sink.entries) != 1 || sink.entries[0].msg != "mihomo: ready" {
		t.Fatalf("unexpected streamed entries: %+v", sink.entries)
	}
}

func TestDefaultHelpersAndConsole(t *testing.T) {
	fixedTime := time.Date(2026, 12, 20, 14, 30, 0, 0, time.UTC)
	sink := &fakeSink{}
	var console bytes.Buffer
	prev := SetDefault(New(Options{
		Syslog:  sink,
		Console: &console,
		Procd:   false,
		Color:   false,
		Now:     func() time.Time { return fixedTime },
	}))
	defer SetDefault(prev)

	Debug("dbg")
	Info("inf")
	Warnf("wrn-%d", 1)
	Errorf("err-%d", 2)
	Log(LevelInfo, "raw")
	Console(LevelInfo, "tty-only")
	Consolef(LevelWarn, "tty-%d", 3)

	if len(sink.entries) != 5 {
		t.Fatalf("expected 5 syslog entries, got %d: %+v", len(sink.entries), sink.entries)
	}
	wantSink := []recordedEntry{
		{level: LevelDebug, msg: "dbg"},
		{level: LevelInfo, msg: "inf"},
		{level: LevelWarn, msg: "wrn-1"},
		{level: LevelError, msg: "err-2"},
		{level: LevelInfo, msg: "raw"},
	}
	for i, want := range wantSink {
		if sink.entries[i] != want {
			t.Fatalf("sink[%d] = %+v, want %+v", i, sink.entries[i], want)
		}
	}

	out := console.String()
	for _, want := range []string{
		"2026-12-20 14:30:00 info: tty-only\n",
		"2026-12-20 14:30:00 warning: tty-3\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("console output missing %q: %q", want, out)
		}
	}

	var procdConsole bytes.Buffer
	procdLogger := New(Options{
		Syslog:  sink,
		Console: &procdConsole,
		Procd:   true,
		Now:     func() time.Time { return fixedTime },
	})
	procdLogger.Console(LevelInfo, "hidden")
	if procdConsole.Len() != 0 {
		t.Fatalf("expected no console output in procd mode, got %q", procdConsole.String())
	}
	if len(sink.entries) != 5 {
		t.Fatalf("expected Console not to write to syslog, got %d entries", len(sink.entries))
	}
}

func TestShouldUseColor(t *testing.T) {
	tests := []struct {
		name    string
		procd   bool
		isTTY   bool
		noColor string
		setNo   bool
		termEnv string
		want    bool
	}{
		{name: "tty color enabled", isTTY: true, termEnv: "xterm-256color", want: true},
		{name: "procd disables color", procd: true, isTTY: true, termEnv: "xterm-256color", want: false},
		{name: "non-tty disables color", isTTY: false, termEnv: "xterm-256color", want: false},
		{name: "NO_COLOR non-empty disables", isTTY: true, noColor: "1", setNo: true, termEnv: "xterm-256color", want: false},
		{name: "NO_COLOR empty keeps color", isTTY: true, noColor: "", setNo: true, termEnv: "xterm-256color", want: true},
		{name: "TERM dumb disables color", isTTY: true, termEnv: "dumb", want: false},
		{name: "TERM empty keeps color", isTTY: true, termEnv: "", want: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.setNo {
				t.Setenv("NO_COLOR", tc.noColor)
			} else {
				prev, existed := os.LookupEnv("NO_COLOR")
				_ = os.Unsetenv("NO_COLOR")
				t.Cleanup(func() {
					if existed {
						_ = os.Setenv("NO_COLOR", prev)
					} else {
						_ = os.Unsetenv("NO_COLOR")
					}
				})
			}
			t.Setenv("TERM", tc.termEnv)
			if got := shouldUseColor(tc.procd, tc.isTTY); got != tc.want {
				t.Fatalf("shouldUseColor(%v, %v) = %v, want %v", tc.procd, tc.isTTY, got, tc.want)
			}
		})
	}
}

func TestCloseClearsDefault(t *testing.T) {
	sink := &fakeSink{}
	prev := SetDefault(New(Options{Syslog: sink, Procd: true}))
	defer SetDefault(prev)

	if err := Close(); err != nil {
		t.Fatalf("Close() failed: %v", err)
	}
	if got := defaultLogger.Load(); got != nil {
		t.Fatalf("expected defaultLogger nil after Close(), got %p", got)
	}
}
