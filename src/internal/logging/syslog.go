package logging

import (
	"log/syslog"
	"sync"
)

type syslogSink struct {
	mu     sync.Mutex
	open   func() (*syslog.Writer, error)
	writer *syslog.Writer
}

func newSyslogSink(tag string) *syslogSink {
	return &syslogSink{open: func() (*syslog.Writer, error) {
		return syslog.New(syslog.LOG_USER|syslog.LOG_INFO, tag)
	}}
}

func (s *syslogSink) connectLocked() error {
	w, err := s.open()
	if err != nil {
		return err
	}
	s.writer = w
	return nil
}

func (s *syslogSink) Write(level Level, msg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.writer == nil {
		if err := s.connectLocked(); err != nil {
			return err
		}
	}
	if err := s.writeOnceLocked(level, msg); err == nil {
		return nil
	}
	_ = s.writer.Close()
	s.writer = nil
	if err := s.connectLocked(); err != nil {
		return err
	}
	return s.writeOnceLocked(level, msg)
}

func (s *syslogSink) writeOnceLocked(level Level, msg string) error {
	switch level {
	case LevelDebug:
		return s.writer.Debug(msg)
	case LevelInfo:
		return s.writer.Info(msg)
	case LevelWarn:
		return s.writer.Warning(msg)
	case LevelError:
		return s.writer.Err(msg)
	default:
		return s.writer.Warning(msg)
	}
}

func (s *syslogSink) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.writer == nil {
		return nil
	}
	err := s.writer.Close()
	s.writer = nil
	return err
}
