package logging

import (
	"io"
	"os"

	term "golang.org/x/term"
)

// InitDefaultWithContext constructs a default logger for tag and installs it as the process-wide logger.
func InitDefaultWithContext(tag string, procd bool, maxLineBytes int) *Logger {
	l := NewDefaultForContext(tag, procd, maxLineBytes)
	SetDefault(l)
	return l
}

// NewDefaultForContext opens a syslog sink for tag and enables ANSI console output only on interactive
// non-dumb TTYs outside procd (and when NO_COLOR is unset or empty).
func NewDefaultForContext(tag string, procd bool, maxLineBytes int) *Logger {
	if tag == "" {
		tag = DefaultTag
	}
	return New(Options{
		Tag:          tag,
		MaxLineBytes: maxLineBytes,
		Syslog:       newSyslogSink(tag),
		Console:      os.Stdout,
		Procd:        procd,
		Color:        shouldUseColor(procd, term.IsTerminal(int(os.Stdout.Fd()))),
	})
}

func shouldUseColor(procd, isTTY bool) bool {
	return !procd && isTTY && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
}

func (opts Options) consoleWriter() io.Writer {
	if opts.Procd {
		return nil
	}
	if opts.Console != nil {
		return opts.Console
	}
	return os.Stdout
}
