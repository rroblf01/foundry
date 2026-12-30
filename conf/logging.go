package conf

import (
	"log/slog"
	"os"
	"strings"
)

// configureLogging applies the logging settings to the default slog logger.
func configureLogging(s *Settings) {
	if s.Logger != nil {
		slog.SetDefault(s.Logger)
		return
	}
	if s.LogLevel == "" && s.LogFormat == "" {
		return
	}
	options := &slog.HandlerOptions{}
	switch strings.ToLower(s.LogLevel) {
	case "debug":
		options.Level = slog.LevelDebug
	case "warn", "warning":
		options.Level = slog.LevelWarn
	case "error":
		options.Level = slog.LevelError
	}
	var handler slog.Handler = slog.NewTextHandler(os.Stderr, options)
	if strings.EqualFold(s.LogFormat, "json") {
		handler = slog.NewJSONHandler(os.Stderr, options)
	}
	slog.SetDefault(slog.New(handler))
}
