package logging

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestANamedLoggerHasItsOwnLevelAndOutput(t *testing.T) {
	var stdout, stderr bytes.Buffer
	loggers := New(Options{
		Level:   slog.LevelWarn,
		Levels:  map[string]slog.Level{"turn": slog.LevelInfo, "quiet": LevelOff},
		Outputs: map[string]Output{"turn": {Stream: "stdout", Format: "json"}},
		Stdout:  &stdout, Stderr: &stderr,
	})

	loggers.Default().Info("below the router's level")
	loggers.Default().Warn("router line")
	loggers.Named("turn").Info("agent turn", "client_ip", "203.0.113.9")
	loggers.Named("other").Info("below the level it inherits")
	loggers.Named("other").Warn("other line")
	loggers.Named("quiet").Error("never written")

	var line map[string]any
	require.NoError(t, json.Unmarshal(stdout.Bytes(), &line), "one JSON object: %s", stdout.String())
	require.Equal(t, "agent turn", line["msg"])
	require.Equal(t, "turn", line[Key])
	require.Equal(t, "203.0.113.9", line["client_ip"])

	lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
	require.Len(t, lines, 2, stderr.String())
	require.Contains(t, lines[0], `msg="router line"`)
	require.NotContains(t, lines[0], Key+"=")
	require.Contains(t, lines[1], `msg="other line" logger=other`)
}

func TestEveryLoggerIsWrappedAndReplaced(t *testing.T) {
	var stdout, stderr bytes.Buffer
	redact := func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == "secret" {
			a.Value = slog.StringValue("[redacted]")
		}
		return a
	}
	wrapped := 0
	loggers := New(Options{
		Outputs: map[string]Output{"turn": {Stream: "stdout", Format: "json"}},
		Stdout:  &stdout, Stderr: &stderr, ReplaceAttr: redact,
		Wrap: func(h slog.Handler) slog.Handler { wrapped++; return h },
	})
	loggers.Default().Info("a", "secret", "s1")
	loggers.Named("turn").Info("b", "secret", "s2")

	require.Equal(t, 2, wrapped)
	require.NotContains(t, stderr.String()+stdout.String(), "s1")
	require.NotContains(t, stderr.String()+stdout.String(), "s2")
}

func TestTheLevelsAndOutputsAreRead(t *testing.T) {
	levels, err := ParseLevels(" turn=info, flow=DEBUG ,quiet=off,")
	require.NoError(t, err)
	require.Equal(t, map[string]slog.Level{"turn": slog.LevelInfo, "flow": slog.LevelDebug, "quiet": LevelOff}, levels)

	outputs, err := ParseOutputs("turn=stdout:json,flow=stderr")
	require.NoError(t, err)
	require.Equal(t, map[string]Output{"turn": {Stream: "stdout", Format: "json"}, "flow": Stderr}, outputs)

	none, err := ParseLevels("")
	require.NoError(t, err)
	require.Empty(t, none)

	for _, bad := range []string{"turn", "=info", "turn=loud"} {
		_, err := ParseLevels(bad)
		require.Error(t, err, bad)
	}
	for _, bad := range []string{"turn=file", "turn=stdout:yaml", "turn="} {
		_, err := ParseOutputs(bad)
		require.Error(t, err, bad)
	}
}
