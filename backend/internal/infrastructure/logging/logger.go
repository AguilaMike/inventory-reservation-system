// Package logging provides the slog.Logger factory used everywhere in
// the Reservation System backend. The JSON envelope produced by this
// logger is the one specified in research.md R-10 and required by
// FR-021 (structured key/value logs for every reservation request and
// every concurrency-critical section).
package logging

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
)

const (
	envLogLevel = "LOG_LEVEL"

	// serviceName is the default `service` attribute attached to every
	// log line so the output is greppable in a multi-service deploy.
	serviceName = "reservation-backend"
)

// New returns a *slog.Logger writing JSON to os.Stdout with the envelope
// research.md R-10 specifies. The level argument wins; if empty, falls
// back to the LOG_LEVEL env var; if that is also empty, defaults to
// INFO. Invalid level strings trigger one warning line and silently
// fall back to INFO so a typo cannot silence the whole process.
//
// Wired by main.go (T023) and injected into use-case constructors
// (T034 ReserveItem, T035 ReclaimExpired, T055 ReleaseReservation per
// the F-02 fix from /speckit.analyze pass 2).
func New(level string) *slog.Logger {
	resolved, parseErr := parseLevel(level)

	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: resolved,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			// Rename the default "time" key to "ts" so the envelope
			// matches research.md R-10 verbatim. Other keys are left
			// untouched.
			if a.Key == slog.TimeKey {
				a.Key = "ts"
			}
			return a
		},
	})

	logger := slog.New(handler).With("service", serviceName)

	if parseErr != nil {
		// Emit the warning AFTER the handler is wired so the line itself
		// is JSON-formatted and tagged with `service`. Use Warn rather
		// than Error: an unknown level is operator error, not runtime.
		logger.Warn("logging.invalid_level", "error", parseErr.Error(), "fallback", "INFO")
	}
	return logger
}

// parseLevel resolves the level from arg / LOG_LEVEL / default.
// Returned error is non-nil only when an explicit (non-empty) value
// failed to parse — in that case the caller emits a warning and uses
// the returned slog.LevelInfo fallback.
func parseLevel(arg string) (slog.Level, error) {
	raw := strings.TrimSpace(arg)
	if raw == "" {
		raw = strings.TrimSpace(os.Getenv(envLogLevel))
	}
	if raw == "" {
		return slog.LevelInfo, nil
	}
	switch strings.ToUpper(raw) {
	case "DEBUG":
		return slog.LevelDebug, nil
	case "INFO":
		return slog.LevelInfo, nil
	case "WARN", "WARNING":
		return slog.LevelWarn, nil
	case "ERROR":
		return slog.LevelError, nil
	default:
		return slog.LevelInfo, fmt.Errorf("unknown level %q (want DEBUG/INFO/WARN/ERROR)", raw)
	}
}
