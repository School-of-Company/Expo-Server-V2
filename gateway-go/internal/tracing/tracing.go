// Package tracing 은 요청마다 새 추적을 만들고, 켜져 있으면 span 을 OTLP/HTTP 로 내보낸다. 동작은 gateway/src/tracing 과 같다.
package tracing

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	"gateway-go/internal/config"
	"gateway-go/internal/eureka"
)

// Tracer 가 nil 이면 내보내지 않는다. 그때도 추적 번호는 만든다.
type Tracer struct {
	tracer   trace.Tracer
	provider *sdktrace.TracerProvider
}

// Start 는 env.Endpoint 가 비어 있으면 nil 을 돌려준다. 내보내기는 뒤에서 묶어서 한다. 수집기가 느리거나 죽으면 큐(2048개)를 넘는
// span 을 버리고 요청은 기다리지 않는다.
func Start(env config.Tracing, log *slog.Logger) (*Tracer, error) {
	if env.Endpoint == "" {
		return nil, nil
	}
	// SDK 는 OTEL_* 변수를 스스로 읽어 목적지, 헤더, 표본, 한도를 바꾼다. 이 게이트웨이의 설정은 위의 두 변수뿐이므로 지운다.
	for _, entry := range os.Environ() {
		if name, _, _ := strings.Cut(entry, "="); strings.HasPrefix(name, "OTEL_") {
			_ = os.Unsetenv(name)
		}
	}
	// 등록하지 않으면 내보내기 실패가 표준 log 로 나가 module 이 없다.
	log = log.With("module", "OpenTelemetry")
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) { log.Error(limit(err.Error())) }))

	exporter, err := otlptracehttp.New(context.Background(),
		otlptracehttp.WithEndpointURL(env.Endpoint),
		// 기본 클라이언트는 HTTP_PROXY 를 따른다. 내부 서버를 부르므로 쓰지 않는다.
		// 리다이렉트를 따라가면 302 는 span 을 말없이 잃고 307 은 같은 묶음을 되풀이해 보낸다. 3xx 를 실패로 남긴다.
		otlptracehttp.WithHTTPClient(&http.Client{
			Transport:     &http.Transport{},
			Timeout:       10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}),
		// 재시도하는 동안에는 실패가 로그에 남지 않는다. 묶음 하나를 버리고 바로 알린다. 다음 묶음이 5초 안에 다시 시도한다.
		otlptracehttp.WithRetry(otlptracehttp.RetryConfig{Enabled: false}),
	)
	if err != nil {
		return nil, err
	}
	return New(sdktrace.NewBatchSpanProcessor(exporter), env.Probability), nil
}

// maxErrorText 는 로그 한 줄에 쓸 오류의 바이트 수다. SDK 는 수집기의 답을 통째로 오류에 싣는다.
const maxErrorText = 500

func limit(s string) string {
	if len(s) <= maxErrorText {
		return s
	}
	return strings.ToValidUTF8(s[:maxErrorText], "") + "..."
}

// New 는 끝난 span 을 processor 로 보낸다.
func New(processor sdktrace.SpanProcessor, probability float64) *Tracer {
	provider := sdktrace.NewTracerProvider(
		sdktrace.WithResource(resource.NewSchemaless(attribute.String("service.name", eureka.AppName))),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(probability))),
		sdktrace.WithSpanProcessor(processor),
	)
	return &Tracer{provider.Tracer(eureka.AppName), provider}
}

// Server 는 클라이언트 요청의 span 을 새 추적으로 시작한다. 클라이언트가 보낸 추적은 잇지 않는다. export 가 거짓이면 번호만 만든다.
func (t *Tracer) Server(ctx context.Context, name string, export bool) (context.Context, trace.Span) {
	if t != nil && export {
		return t.tracer.Start(ctx, name, trace.WithNewRoot(), trace.WithSpanKind(trace.SpanKindServer))
	}
	var id struct {
		trace trace.TraceID
		span  trace.SpanID
	}
	_, _ = rand.Read(id.trace[:]) // crypto/rand.Read 는 실패하지 않는다
	_, _ = rand.Read(id.span[:])
	// 표본으로 표시해야 게이트웨이가 내보내지 않아도 서비스가 자신의 span 을 내보낸다.
	ctx = trace.ContextWithSpanContext(ctx, trace.NewSpanContext(trace.SpanContextConfig{TraceID: id.trace, SpanID: id.span, TraceFlags: trace.FlagsSampled}))
	return ctx, trace.SpanFromContext(ctx)
}

// Client 는 서비스로 보내는 시도 하나의 span 이다. 내보내지 않으면 Server 의 span 을 그대로 쓴다.
func (t *Tracer) Client(ctx context.Context, name string) (context.Context, trace.Span) {
	if t == nil {
		return ctx, trace.SpanFromContext(ctx)
	}
	return t.tracer.Start(ctx, name, trace.WithSpanKind(trace.SpanKindClient))
}

// Shutdown 은 남은 span 을 ctx 가 끝나기 전까지만 내보낸다. 다 내보내지 못하면 로그를 남긴다.
func (t *Tracer) Shutdown(ctx context.Context) error {
	if t == nil {
		return nil
	}
	err := t.provider.Shutdown(ctx)
	if err != nil {
		otel.Handle(fmt.Errorf("tracing shutdown did not finish; any spans still waiting are dropped: %w", err))
	}
	return err
}

// Traceparent 는 ctx 의 span 을 부모로 알리는 W3C 헤더 값이다. 추적이 없으면 빈 문자열이다.
func Traceparent(ctx context.Context) string {
	span := trace.SpanContextFromContext(ctx)
	if !span.IsValid() {
		return ""
	}
	flags := "-00"
	if span.IsSampled() {
		flags = "-01"
	}
	return "00-" + span.TraceID().String() + "-" + span.SpanID().String() + flags
}
