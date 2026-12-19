// Package logging 은 Python 서버(structlog JSON, common/logging.py)와 같은 키로 로그를 낸다:
// event, level(소문자), timestamp(UTC, 마이크로초, Z), service, logger.
package logging

import (
	"io"
	"log/slog"
	"strings"
)

func New(w io.Writer, service, logger string) *slog.Logger {
	h := slog.NewJSONHandler(w, &slog.HandlerOptions{ReplaceAttr: replace})
	return slog.New(h).With("service", service, "logger", logger)
}

func replace(groups []string, a slog.Attr) slog.Attr {
	if len(groups) > 0 {
		return a
	}
	switch a.Key {
	case slog.MessageKey:
		a.Key = "event"
	case slog.TimeKey:
		a.Key = "timestamp"
		a.Value = slog.StringValue(a.Value.Time().UTC().Format("2006-01-02T15:04:05.000000Z"))
	case slog.LevelKey:
		// structlog 이름: debug · info · warning · error
		level := a.Value.Any().(slog.Level)
		name := strings.ToLower(level.String())
		if level == slog.LevelWarn {
			name = "warning"
		}
		a.Value = slog.StringValue(name)
	}
	return a
}
