// Package jst_log provides a logger for servers running NATS.
package jst_log

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nats-io/nats.go"
)

// Level represents the severity of a log message
type Level int

const (
	// Debug level for detailed troubleshooting
	Debug Level = iota - 1
	// Info level for general operational information
	Info
	// Warn level for potentially harmful situations
	Warn
	// Error level for errors that might still allow the application to continue
	Error
	// Fatal level for severe errors that prevent normal operation
	Fatal
)

type LoggerSubjects struct {
	base  string
	debug string
	info  string
	warn  string
	err   string
	fatal string
}
type LogMessage struct {
	level Level
	msg   string
}
type Logger struct {
	nc          *nats.Conn
	appName     string
	breadcrumbs []string
	conf        LoggerSubjects
	level       Level
	queue       []LogMessage
	children    []*Logger
	mu          sync.RWMutex // Protects queue and children access
}

// NewLogger creates a new Logger instance with the specified application name and subject configuration. The logger starts with the Info level, no NATS connection, and empty breadcrumbs and children.
func NewLogger(appName string, subjects LoggerSubjects) *Logger {
	logger := &Logger{
		nc:          nil,
		appName:     appName,
		conf:        subjects,
		breadcrumbs: []string{},
		level:       Info,
		children:    []*Logger{},
	}
	return logger
}
func (l *Logger) Connect(nc *nats.Conn) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.nc = nc

	// publish queued messages
	for _, msg := range l.queue {
		l.log(msg.level, msg.msg)
	}
	l.queue = []LogMessage{}

	// connect spawned loggers
	for _, child := range l.children {
		child.Connect(nc)
	}
	l.children = []*Logger{}
}

func (l *Logger) IsConnected() bool {
	return l.nc != nil
}

// DefaultSubjects returns a LoggerSubjects struct with default subject strings for base and each log level.
func DefaultSubjects() LoggerSubjects {
	return LoggerSubjects{
		base:  "log",
		debug: "debug",
		info:  "info",
		warn:  "warn",
		err:   "error",
		fatal: "fatal",
	}
}

func (l *Logger) WithBreadcrumb(breadcrumb string) *Logger {
	l.mu.Lock()
	defer l.mu.Unlock()

	newLogger := &Logger{
		nc:          l.nc,
		conf:        l.conf,
		breadcrumbs: append(l.breadcrumbs, breadcrumb),
		appName:     l.appName,
	}

	l.children = append(l.children, newLogger)
	return newLogger
}

func (l *Logger) Debug(msg string, args ...any) {
	l.log(Debug, msg, args...)
}

func (l *Logger) Info(msg string, args ...any) {
	l.log(Info, msg, args...)
}

func (l *Logger) Warn(msg string, args ...any) {
	l.log(Warn, msg, args...)
}

func (l *Logger) Error(msg string, args ...any) {
	l.log(Error, msg, args...)
}

func (l *Logger) Fatal(msg string, args ...any) {
	l.log(Fatal, msg, args...)
}

func (l *Logger) log(level Level, msg string, args ...any) {
	msg = strings.TrimSuffix(msg, "\n")

	// Redact transport errors before either local output or NATS publication.
	if len(args) > 0 {
		args = slices.Clone(args)
		for i, arg := range args {
			if err, ok := arg.(error); ok {
				args[i] = ErrorCode(err)
			}
		}
		msg = fmt.Sprintf(msg, args...)
	}

	if l.nc == nil {
		fmt.Printf("[local] deploy_version=%s %s\n", Version(), msg)
		l.mu.Lock()
		l.queue = append(l.queue, LogMessage{level, msg})
		l.mu.Unlock()
		return
	}
	unixMicro := strconv.FormatInt(time.Now().UnixMicro(), 10)

	levelStr := []string{l.conf.debug, l.conf.info, l.conf.warn, l.conf.err, l.conf.fatal}[level+1]

	// Create headers
	headers := nats.Header{
		"level":          []string{levelStr},
		"timestamp":      []string{unixMicro},
		"app":            []string{l.appName},
		"deploy_version": []string{Version()},
		"breadcrumbs":    []string{strings.Join(l.breadcrumbs, ".")},
	}

	// Create message with headers
	m := nats.NewMsg(l.conf.base + "." + l.appName + "." + levelStr)
	m.Header = headers
	m.Data = []byte(msg)

	// Publish the message
	if err := l.nc.PublishMsg(m); err != nil {
		fmt.Printf("[local log, nats error] deploy_version=%s %s\n", Version(), msg)
	}
}

// LevelFromString parses a string and returns the corresponding Level constant.
// Returns an error if the input does not match a known log level.
func LevelFromString(level string) (Level, error) {
	switch strings.ToLower(level) {
	case "debug":
		return Debug, nil
	case "info":
		return Info, nil
	case "warn":
		return Warn, nil
	case "error":
		return Error, nil
	case "fatal":
		return Fatal, nil
	default:
		return Info, fmt.Errorf("invalid log level: %s", level)
	}
}
