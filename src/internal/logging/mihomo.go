package logging

import (
	"bufio"
	"bytes"
	"io"
	"strings"
)

const (
	// DefaultMaxLineBytes caps individual mihomo log lines to protect RAM and logd.
	DefaultMaxLineBytes = 8192

	tlsHandshakeNoise = "http: TLS handshake error from "
)

// ParseMihomoLine classifies and normalizes a raw Mihomo stdout/stderr line.
// It returns ok=false for empty lines and suppressed TLS handshake noise.
func ParseMihomoLine(raw string, maxLineBytes int) (Level, string, bool) {
	line := strings.TrimRight(raw, "\r\n")
	if strings.TrimSpace(line) == "" {
		return LevelInfo, "", false
	}
	if strings.Contains(line, tlsHandshakeNoise) {
		return LevelInfo, "", false
	}

	var level Level
	var msg string
	switch {
	case strings.Contains(line, "msg="):
		level = parseLevelToken(extractFieldValue(line, "level="))
		msg = extractMsgValue(line)
	case strings.Contains(line, "[") && strings.Contains(line, "]"):
		before, rest, _ := strings.Cut(line, "[")
		_, after, ok := strings.Cut(rest, "]")
		if ok {
			level = parseLevelToken(strings.TrimSpace(before))
			msg = strings.TrimPrefix(after, " ")
		} else {
			level, msg = classifyFallback(line)
		}
	default:
		level, msg = classifyFallback(line)
	}

	if maxLineBytes > 0 && len(msg) > maxLineBytes {
		msg = msg[:maxLineBytes] + "..."
	}
	return level, "mihomo: " + msg, true
}

// PipeMihomoLogs reads lines from r until EOF, truncating lines longer than MaxLineBytes
// without failing on oversized lines (unlike bufio.Scanner).
func (l *Logger) PipeMihomoLogs(r io.Reader) {
	br := bufio.NewReader(r)
	var buf bytes.Buffer
	for {
		line, err := readBoundedLine(br, &buf, l.maxLineBytes)
		if len(line) > 0 {
			if level, msg, ok := ParseMihomoLine(line, l.maxLineBytes); ok {
				l.Log(level, msg)
			}
		}
		if err != nil {
			return
		}
	}
}

// MihomoWriter returns an io.WriteCloser that parses and forwards Mihomo output lines into l.
// Closing the returned writer terminates the background reader goroutine and closes done.
func (l *Logger) MihomoWriter() (io.WriteCloser, <-chan struct{}) {
	pr, pw := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer pr.Close()
		l.PipeMihomoLogs(pr)
	}()
	return pw, done
}

func readBoundedLine(br *bufio.Reader, buf *bytes.Buffer, limit int) (string, error) {
	if limit <= 0 {
		limit = DefaultMaxLineBytes
	}
	frag, err := br.ReadSlice('\n')
	if err != bufio.ErrBufferFull {
		frag = bytes.TrimRight(frag, "\r\n")
		if len(frag) <= limit {
			return string(frag), err
		}
	}

	buf.Reset()
	for {
		if err != bufio.ErrBufferFull {
			frag = bytes.TrimRight(frag, "\r\n")
		}
		remaining := limit - buf.Len()
		if len(frag) > remaining {
			buf.Write(frag[:remaining])
			buf.WriteString("...")
			// Drain the rest so a truncated line never becomes a second entry.
			for err == bufio.ErrBufferFull {
				_, err = br.ReadSlice('\n')
			}
			return buf.String(), err
		}
		buf.Write(frag)
		if err != bufio.ErrBufferFull {
			return buf.String(), err
		}
		frag, err = br.ReadSlice('\n')
	}
}

func extractFieldValue(line, key string) string {
	idx := strings.Index(line, key)
	if idx < 0 {
		return ""
	}
	rest := line[idx+len(key):]
	if end := strings.IndexByte(rest, ' '); end >= 0 {
		return rest[:end]
	}
	return rest
}

func extractMsgValue(line string) string {
	idx := strings.Index(line, "msg=")
	if idx < 0 {
		return line
	}
	rest := line[idx+len("msg="):]
	if !strings.HasPrefix(rest, `"`) {
		return strings.TrimSpace(rest)
	}
	var b strings.Builder
	escaped := false
	for i := 1; i < len(rest); i++ {
		c := rest[i]
		if escaped {
			b.WriteByte(c)
			escaped = false
			continue
		}
		if c == '\\' {
			escaped = true
			continue
		}
		if c == '"' {
			return b.String()
		}
		b.WriteByte(c)
	}
	return b.String()
}

func parseLevelToken(tok string) Level {
	switch strings.ToUpper(strings.TrimSpace(tok)) {
	case "INFO":
		return LevelInfo
	case "WARN", "WARNING":
		return LevelWarn
	case "ERRO", "ERROR":
		return LevelError
	case "DEBG", "DEBUG":
		return LevelDebug
	default:
		return LevelInfo
	}
}

func classifyFallback(line string) (Level, string) {
	lower := strings.ToLower(line)
	switch {
	case strings.Contains(lower, "error"), strings.HasPrefix(lower, "erro["), strings.HasPrefix(lower, "erro "):
		return LevelError, line
	case strings.Contains(lower, "warn"):
		return LevelWarn, line
	default:
		return LevelInfo, line
	}
}
