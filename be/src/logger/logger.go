package logger

import (
	"fmt"
	"time"
)

var LOGGER *Logger

// TextColor defines terminal color codes
type TextColor struct {
	Reset   string
	Black   string
	Red     string
	Green   string
	Yellow  string
	Blue    string
	Magenta string
	Cyan    string
	White   string
}

// Default ANSI colors
var Colors = TextColor{
	Reset:   "\x1b[0m",
	Black:   "\x1b[30m",
	Red:     "\x1b[31m",
	Green:   "\x1b[32m",
	Yellow:  "\x1b[33m",
	Blue:    "\x1b[34m",
	Magenta: "\x1b[35m",
	Cyan:    "\x1b[36m",
	White:   "\x1b[37m",
}

type Logger struct {
	prefix        string
	enableTime    bool
	enableColors  bool
	timeFormat    string
	messageFormat string
}

// Option defines a functional option for the logger
type Option func(*Logger)

// WithPrefix sets a custom prefix
func WithPrefix(prefix string) Option {
	return func(l *Logger) {
		l.prefix = prefix
	}
}

// WithTimestamp enables timestamp in logs
func WithTimestamp(format string) Option {
	return func(l *Logger) {
		l.enableTime = true
		l.timeFormat = format
	}
}

// WithoutColors disables color output
func WithoutColors() Option {
	return func(l *Logger) {
		l.enableColors = false
	}
}

// New creates a new Logger with options
func New(options ...Option) *Logger {
	l := &Logger{
		prefix:        "LOGGER",
		enableTime:    false,
		enableColors:  true,
		timeFormat:    "15:04:05",
		messageFormat: "[%s] %s",
	}
	for _, opt := range options {
		opt(l)
	}

	LOGGER = l

	return l
}

// generic log function
func (l *Logger) log(color, level, message string) {
	timestamp := ""
	if l.enableTime {
		timestamp = time.Now().Format(l.timeFormat)
	}

	// Build the line
	var line string
	if l.enableTime {
		line = fmt.Sprintf("[%s] [%s] %s", l.prefix, timestamp, message)
	} else {
		line = fmt.Sprintf("[%s] %s", l.prefix, message)
	}

	if l.enableColors && color != "" {
		fmt.Printf("%s%s%s\n", color, line, Colors.Reset)
	} else {
		fmt.Println(line)
	}
}

func (l *Logger) Info(message string) {
	l.log(Colors.White, "INFO", message)
}

func (l *Logger) Success(message string) {
	l.log(Colors.Green, "SUCCESS", message)
}

func (l *Logger) Warning(message string) {
	l.log(Colors.Yellow, "WARNING", message)
}

func (l *Logger) Error(message string) {
	l.log(Colors.Red, "ERROR", message)
}

func (l *Logger) Notification(message string) {
	l.log(Colors.Magenta, "NOTIFY", message)
}

func (l *Logger) Clear() {
	fmt.Print("\033[H\033[2J")
}
