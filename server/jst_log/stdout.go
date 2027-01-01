package jst_log

import (
	"fmt"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
)

type LogLevel int

const (
	LogLevelDebug LogLevel = iota - 1
	LogLevelInfo
	LogLevelWarn
	LogLevelError
	LogLevelFatal
)

type StdOutService struct {
	nc    *nats.Conn
	base  string
	conf  LoggerSubjects
	level LogLevel
}

// StdOut creates a StdOutService that subscribes to NATS subjects for various log levels and prints received log messages to standard output if they meet the configured log level threshold.
//
// Returns the initialized StdOutService.
func StdOut(nc *nats.Conn, base string, conf LoggerSubjects, level LogLevel) *StdOutService {
	svc := &StdOutService{nc: nc, base: base, conf: conf, level: level}

	for level, name := range map[LogLevel]string{
		LogLevelDebug: conf.debug, LogLevelInfo: conf.info, LogLevelWarn: conf.warn,
		LogLevelError: conf.err, LogLevelFatal: conf.fatal,
	} {
		_, err := nc.Subscribe(base+"."+name, func(m *nats.Msg) {
			if svc.level <= level {
				fmt.Print(logLine(name, m))
			}
		})
		if err != nil {
			panic(err)
		}
	}
	time.Sleep(1 * time.Millisecond) // TODO: refactor this hack
	return svc
}

func logLine(level string, m *nats.Msg) string {
	// A subscriber can still be running a different image from the publisher.
	version := m.Header.Get("deploy_version")
	if !ValidVersion(version) {
		version = "unknown"
	}
	return fmt.Sprintf("%s [%s] deploy_version=%s %s\n", level, m.Header.Get("breadcrumbs"), version, m.Data)
}

func (s *StdOutService) SetLevel(level LogLevel) {
	s.level = level
}

// LogLevelFromString parses a string and returns the corresponding LogLevel constant.
// Returns an error if the input does not match a known log level.
func LogLevelFromString(level string) (LogLevel, error) {
	switch strings.ToLower(level) {
	case "debug":
		return LogLevelDebug, nil
	case "info":
		return LogLevelInfo, nil
	case "warn":
		return LogLevelWarn, nil
	case "error":
		return LogLevelError, nil
	case "fatal":
		return LogLevelFatal, nil
	default:
		return LogLevelInfo, fmt.Errorf("invalid log level: %s", level)
	}
}
