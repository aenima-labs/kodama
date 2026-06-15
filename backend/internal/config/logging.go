package config

import (
	"log/slog"
	"os"
	"strings"
)

// ParseLevel maps a textual log level to a slog.Level.
// Unknown values fall back to info.
func ParseLevel(level string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// NewLogger builds a *slog.Logger from the LogConfig, honouring both the
// configured level and format. Previously the entrypoints constructed the
// handler with nil options, which silently pinned the level at info and
// discarded every debug log (audio/VAD/track events). This wires the level
// through so `log.level: debug` actually surfaces those logs.
//
// At debug level source locations are attached to make it easier to trace
// where a given line was emitted.
func NewLogger(cfg LogConfig) *slog.Logger {
	level := ParseLevel(cfg.Level)
	opts := &slog.HandlerOptions{
		Level:     level,
		AddSource: level <= slog.LevelDebug,
	}

	var handler slog.Handler
	if strings.ToLower(cfg.Format) == "json" {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		handler = slog.NewTextHandler(os.Stdout, opts)
	}
	return slog.New(handler)
}
