// Package logging 은 Expo 공통 로그 형식을 쓴다. 한 줄에 JSON 객체 하나이고 키는 @timestamp, level, service, module, message 다.
// 수집기는 이 이름만 읽는다(.claude/rules/gateway/logging.md).
package logging

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"go.opentelemetry.io/otel/trace"

	"gateway-go/internal/eureka"
)

// New 는 level 이상의 줄을 out 에 쓰는 로거를 만든다. module 은 With("module", ...)으로 붙이고, 없으면 "app" 이다.
// 요청의 ctx 를 받는 함수(ErrorContext 등)로 쓴 줄에는 traceId 가 붙는다.
func New(out io.Writer, level slog.Level) *slog.Logger {
	json := slog.NewJSONHandler(out, &slog.HandlerOptions{Level: level, ReplaceAttr: rename})
	return slog.New(handler{Handler: json}).With("service", eureka.AppName)
}

func rename(groups []string, attr slog.Attr) slog.Attr {
	if len(groups) > 0 {
		return attr
	}
	switch attr.Key {
	case slog.TimeKey:
		return slog.String("@timestamp", attr.Value.Time().UTC().Format("2006-01-02T15:04:05.000Z"))
	case slog.MessageKey:
		attr.Key = "message"
	case slog.LevelKey:
		if level, ok := attr.Value.Any().(slog.Level); ok && level < slog.LevelDebug {
			return slog.String(slog.LevelKey, "TRACE")
		}
	}
	return attr
}

// handler 는 줄마다 빠진 module 과 요청의 traceId 를 채운다.
type handler struct {
	slog.Handler
	hasModule bool
}

func (h handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	for _, attr := range attrs {
		h.hasModule = h.hasModule || attr.Key == "module"
	}
	h.Handler = h.Handler.WithAttrs(attrs)
	return h
}

func (h handler) WithGroup(name string) slog.Handler {
	h.Handler = h.Handler.WithGroup(name)
	return h
}

func (h handler) Handle(ctx context.Context, record slog.Record) error {
	hasModule := h.hasModule
	record.Attrs(func(attr slog.Attr) bool {
		hasModule = hasModule || attr.Key == "module"
		return !hasModule
	})
	if !hasModule {
		record.AddAttrs(slog.String("module", "app"))
	}
	if span := trace.SpanContextFromContext(ctx); span.HasTraceID() {
		record.AddAttrs(slog.String("traceId", span.TraceID().String()))
	}
	return h.Handler.Handle(ctx, record)
}

// Mirror 는 out 과 `<dir>/expo-gateway/app.log` 에 함께 쓴다. 로컬 Loki 가 이 파일을 읽는다. out 에 먼저 써서 파일이 실패해도
// stdout 에는 남는다. 파일은 프로세스가 끝날 때까지 연다.
func Mirror(out io.Writer, dir string) (io.Writer, error) {
	path := filepath.Join(dir, eureka.AppName, "app.log")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	return io.MultiWriter(out, file), nil
}
