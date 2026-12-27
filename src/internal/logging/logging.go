package logging

import (
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// DefaultTag is the syslog program tag used by JustClash.
	DefaultTag = "justclash"

	ansiReset  = "\033[0m"
	ansiGray   = "\033[90m"
	ansiRed    = "\033[1;31m"
	ansiGreen  = "\033[1;32m"
	ansiYellow = "\033[1;33m"
	ansiCyan   = "\033[1;36m"
)

// Level identifies a log severity.
type Level int

const (
	LevelDebug Level = iota
	LevelInfo
	LevelWarn
	LevelError
)

// String returns the label written to console output and aligned with LuCI logs.js.
func (l Level) String() string {
	switch l {
	case LevelDebug:
		return "debug"
	case LevelInfo:
		return "info"
	case LevelWarn:
		return "warning"
	case LevelError:
		return "error"
	default:
		return "warning"
	}
}

func (l Level) color() string {
	switch l {
	case LevelDebug:
		return ansiCyan
	case LevelInfo:
		return ansiGreen
	case LevelWarn:
		return ansiYellow
	case LevelError:
		return ansiRed
	default:
		return ansiYellow
	}
}

// Sink delivers log entries to syslog or a test double.
type Sink interface {
	Write(level Level, msg string) error
	Close() error
}

var defaultLogger atomic.Pointer[Logger]

// Default returns the process-wide logger, initializing it lazily if needed.
func Default() *Logger {
	if l := defaultLogger.Load(); l != nil {
		return l
	}
	l := NewDefault(DefaultTag)
	if defaultLogger.CompareAndSwap(nil, l) {
		return l
	}
	_ = l.Close()
	return defaultLogger.Load()
}

// SetDefault replaces the process-wide logger and returns the previous instance.
func SetDefault(l *Logger) *Logger {
	return defaultLogger.Swap(l)
}

// InitDefault constructs a default logger for tag with console output and installs it as the process-wide logger.
func InitDefault(tag string) *Logger {
	return InitDefaultWithContext(tag, false, DefaultMaxLineBytes)
}

// Close clears and closes the process-wide logger, if initialized.
func Close() error {
	l := defaultLogger.Swap(nil)
	if l == nil {
		return nil
	}
	return l.Close()
}

// Log writes a message at level through the default logger.
func Log(level Level, msg string) { Default().Log(level, msg) }

// Console writes a message to the console without sending it to syslog.
func Console(level Level, msg string) { Default().Console(level, msg) }

// Consolef formats and writes a message to the console without sending it to syslog.
func Consolef(level Level, format string, args ...any) { Default().Consolef(level, format, args...) }

// Debug logs a debug-level message through the default logger.
func Debug(msg string) { Default().Debug(msg) }

// Info logs an info-level message through the default logger.
func Info(msg string) { Default().Info(msg) }

// Warn logs a warning-level message through the default logger.
func Warn(msg string) { Default().Warn(msg) }

// Error logs an error-level message through the default logger.
func Error(msg string) { Default().Error(msg) }

// Debugf formats and logs a debug-level message through the default logger.
func Debugf(format string, args ...any) { Default().Debugf(format, args...) }

// Infof formats and logs an info-level message through the default logger.
func Infof(format string, args ...any) { Default().Infof(format, args...) }

// Warnf formats and logs a warning-level message through the default logger.
func Warnf(format string, args ...any) { Default().Warnf(format, args...) }

// Errorf formats and logs an error-level message through the default logger.
func Errorf(format string, args ...any) { Default().Errorf(format, args...) }

// Options configures a Logger instance.
type Options struct {
	Tag          string
	Syslog       Sink
	Console      io.Writer
	Procd        bool
	Color        bool
	MaxLineBytes int
	Now          func() time.Time
}

// Logger writes messages to syslog (user.{debug,info,warning,err}) and,
// when enabled, to a console writer.
type Logger struct {
	mu           sync.Mutex
	sink         Sink
	console      io.Writer
	color        bool
	maxLineBytes int
	now          func() time.Time
}

// New constructs a Logger with the provided options.
func New(opts Options) *Logger {
	maxBytes := opts.MaxLineBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxLineBytes
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	console := opts.consoleWriter()
	return &Logger{
		sink:         opts.Syslog,
		console:      console,
		color:        opts.Color && console != nil,
		maxLineBytes: maxBytes,
		now:          now,
	}
}

// NewDefault opens a syslog sink for tag with console output.
func NewDefault(tag string) *Logger {
	return NewDefaultForContext(tag, false, DefaultMaxLineBytes)
}

// Close releases the underlying syslog sink, if any.
func (l *Logger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sink == nil {
		return nil
	}
	return l.sink.Close()
}

// Debug logs a debug-level message.
func (l *Logger) Debug(msg string) { l.Log(LevelDebug, msg) }

// Info logs an info-level message.
func (l *Logger) Info(msg string) { l.Log(LevelInfo, msg) }

// Warn logs a warning-level message.
func (l *Logger) Warn(msg string) { l.Log(LevelWarn, msg) }

// Error logs an error-level message.
func (l *Logger) Error(msg string) { l.Log(LevelError, msg) }

// Debugf formats and logs a debug-level message.
func (l *Logger) Debugf(format string, args ...any) { l.Log(LevelDebug, fmt.Sprintf(format, args...)) }

// Infof formats and logs an info-level message.
func (l *Logger) Infof(format string, args ...any) { l.Log(LevelInfo, fmt.Sprintf(format, args...)) }

// Warnf formats and logs a warning-level message.
func (l *Logger) Warnf(format string, args ...any) { l.Log(LevelWarn, fmt.Sprintf(format, args...)) }

// Errorf formats and logs an error-level message.
func (l *Logger) Errorf(format string, args ...any) { l.Log(LevelError, fmt.Sprintf(format, args...)) }

// Console writes msg to the console writer without sending it to syslog.
func (l *Logger) Console(level Level, msg string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.console == nil {
		return
	}
	l.writeConsoleLocked(level, msg)
}

// Consolef formats and writes msg to the console writer without sending it to syslog.
func (l *Logger) Consolef(level Level, format string, args ...any) {
	l.Console(level, fmt.Sprintf(format, args...))
}

// Log sends msg to syslog and, when enabled, formats it to the console.
func (l *Logger) Log(level Level, msg string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	syslogErr := error(nil)
	if l.sink != nil {
		syslogErr = l.sink.Write(level, msg)
	}
	if l.console == nil {
		if syslogErr != nil {
			_, _ = fmt.Fprintf(os.Stderr, "%s %s: %s\n", l.now().Format(time.DateTime), level.String(), msg)
		}
		return
	}
	l.writeConsoleLocked(level, msg)
}

func (l *Logger) writeConsoleLocked(level Level, msg string) {
	if l.color {
		_, _ = fmt.Fprintf(l.console, "%s%s%s %s%s:%s %s\n",
			ansiGray, l.now().Format(time.DateTime), ansiReset,
			level.color(), level.String(), ansiReset,
			msg,
		)
		return
	}
	_, _ = fmt.Fprintf(l.console, "%s %s: %s\n", l.now().Format(time.DateTime), level.String(), msg)
}
