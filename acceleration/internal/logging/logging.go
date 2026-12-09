// Package logging builds the router's loggers: the one most lines go through, and named ones
// (the turn log) whose level and output a deployment sets on their own, so one can be turned
// up, turned off or sent somewhere else without touching the rest.
package logging

import (
	"fmt"
	"io"
	"log/slog"
	"math"
	"slices"
	"strings"
)

// LevelOff is a level no line reaches: a named logger set to "off" logs nothing.
const LevelOff = slog.Level(math.MaxInt32)

// Key is the attribute a named logger puts on each of its lines, its name, which is what a
// log pipeline routes the lines by.
const Key = "logger"

// Output is where a logger writes, and in what form.
type Output struct {
	// Stream is "stderr" or "stdout".
	Stream string
	// Format is "text" (slog's key=value) or "json", one object per line.
	Format string
}

// Stderr is where a logger writes when nothing says otherwise.
var Stderr = Output{Stream: "stderr", Format: "text"}

var (
	streams = []string{"stderr", "stdout"}
	formats = []string{"text", "json"}
)

// Options are the levels and outputs of the router's loggers.
type Options struct {
	// Level is the level of every logger not given its own.
	Level slog.Level
	// Levels is the level of each named logger that has its own.
	Levels map[string]slog.Level
	// Outputs is where each named logger that does not write to Stderr writes. The router's own
	// logger always writes there.
	Outputs map[string]Output
	// Stdout and Stderr are the streams; nil is io.Discard.
	Stdout, Stderr io.Writer
	// ReplaceAttr runs on every attribute of every logger.
	ReplaceAttr func(groups []string, a slog.Attr) slog.Attr
	// Wrap, when set, wraps every logger's handler.
	Wrap func(slog.Handler) slog.Handler
}

// Loggers are the router's loggers.
type Loggers struct {
	options Options
	root    *slog.Logger
}

// New builds the loggers.
func New(options Options) *Loggers {
	loggers := &Loggers{options: options}
	loggers.root = slog.New(loggers.handler(Stderr, options.Level))
	return loggers
}

// Default is the router's own logger.
func (l *Loggers) Default() *slog.Logger { return l.root }

// Named is the logger called name, at its own level when it has one and the router's
// otherwise, writing where its output says. Each line carries logger=name.
func (l *Loggers) Named(name string) *slog.Logger {
	level, ok := l.options.Levels[name]
	if !ok {
		level = l.options.Level
	}
	output, ok := l.options.Outputs[name]
	if !ok {
		output = Stderr
	}
	return slog.New(l.handler(output, level)).With(Key, name)
}

func (l *Loggers) handler(output Output, level slog.Level) slog.Handler {
	w := l.options.Stderr
	if output.Stream == "stdout" {
		w = l.options.Stdout
	}
	if w == nil {
		w = io.Discard
	}
	options := &slog.HandlerOptions{Level: level, ReplaceAttr: l.options.ReplaceAttr}
	var handler slog.Handler = slog.NewTextHandler(w, options)
	if output.Format == "json" {
		handler = slog.NewJSONHandler(w, options)
	}
	if l.options.Wrap != nil {
		handler = l.options.Wrap(handler)
	}
	return handler
}

// ParseLevel reads a level: debug, info, warn, error, an offset of one (warn+2), or off.
func ParseLevel(text string) (slog.Level, error) {
	if strings.EqualFold(text, "off") {
		return LevelOff, nil
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(text)); err != nil {
		return 0, fmt.Errorf("logging: %q is not a level: debug, info, warn, error or off", text)
	}
	return level, nil
}

// ParseLevels reads each named logger's level, as name=level pairs separated by commas
// (turn=info,flow=debug). Empty is none.
func ParseLevels(text string) (map[string]slog.Level, error) {
	levels := map[string]slog.Level{}
	err := pairs(text, func(name, value string) error {
		level, err := ParseLevel(value)
		levels[name] = level
		return err
	})
	return levels, err
}

// ParseOutputs reads where each named logger writes, as name=stream[:format] pairs separated
// by commas (turn=stdout:json). The format defaults to text.
func ParseOutputs(text string) (map[string]Output, error) {
	outputs := map[string]Output{}
	err := pairs(text, func(name, value string) error {
		stream, format, _ := strings.Cut(value, ":")
		if format == "" {
			format = "text"
		}
		if !slices.Contains(streams, stream) || !slices.Contains(formats, format) {
			return fmt.Errorf("logging: %s=%s is not an output: stderr or stdout, then :text or :json", name, value)
		}
		outputs[name] = Output{Stream: stream, Format: format}
		return nil
	})
	return outputs, err
}

func pairs(text string, each func(name, value string) error) error {
	for _, pair := range strings.Split(text, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		name, value, ok := strings.Cut(pair, "=")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if !ok || name == "" || value == "" {
			return fmt.Errorf("logging: %q is not name=value", pair)
		}
		if err := each(name, value); err != nil {
			return err
		}
	}
	return nil
}
