package tracing

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	"gateway-go/internal/config"
)

// collector 는 OTLP/HTTP 요청을 모으는 수집기다.
type collector struct {
	*httptest.Server
	mu     sync.Mutex
	bodies [][]byte
	header http.Header
}

func newCollector(t *testing.T, handle http.HandlerFunc) *collector {
	c := &collector{}
	c.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if handle != nil {
			handle(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("Content-Encoding") == "gzip" {
			reader, _ := gzip.NewReader(bytes.NewReader(body))
			body, _ = io.ReadAll(reader)
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		c.bodies, c.header = append(c.bodies, body), r.Header
	}))
	t.Cleanup(c.Close)
	return c
}

var traceparent = regexp.MustCompile(`^00-([0-9a-f]{32})-([0-9a-f]{16})-(0[01])$`)

// 내보내지 않아도 요청마다 새 추적을 만들고 표본으로 표시한다. 서비스가 그 추적에 이어 붙인다.
func TestWithoutExport(t *testing.T) {
	tracer, err := Start(config.Tracing{Probability: 1}, slog.New(slog.DiscardHandler))
	if err != nil || tracer != nil {
		t.Fatalf("%v %v", tracer, err)
	}
	seen := map[string]bool{}
	for range 100 {
		ctx, span := tracer.Server(t.Context(), "GET /", true)
		child, clientSpan := tracer.Client(ctx, "GET")
		got := traceparent.FindStringSubmatch(Traceparent(child))
		if got == nil || got[3] != "01" || got[1] != span.SpanContext().TraceID().String() || seen[got[1]] || span.IsRecording() || clientSpan.IsRecording() {
			t.Fatalf("%q", Traceparent(child))
		}
		seen[got[1]] = true
	}
	if err := tracer.Shutdown(t.Context()); err != nil {
		t.Error(err)
	}
	if Traceparent(t.Context()) != "" {
		t.Error("추적이 없는데 헤더를 만들었다")
	}
}

func TestExport(t *testing.T) {
	c := newCollector(t, nil)
	// SDK 가 스스로 읽는 변수로 목적지, 헤더, 표본, 자원 정보가 바뀌면 안 된다.
	for name, value := range map[string]string{
		"OTEL_EXPORTER_OTLP_ENDPOINT": "http://127.0.0.1:1", "OTEL_EXPORTER_OTLP_HEADERS": "x-secret=1", "OTEL_EXPORTER_OTLP_TRACES_COMPRESSION": "gzip", "OTEL_TRACES_SAMPLER": "always_off",
		"OTEL_RESOURCE_ATTRIBUTES": "leak=resource", "OTEL_SERVICE_NAME": "other", "OTEL_SDK_DISABLED": "true", "OTEL_BSP_MAX_QUEUE_SIZE": "1", "OTEL_SPAN_ATTRIBUTE_COUNT_LIMIT": "0", "HTTP_PROXY": "http://127.0.0.1:1",
	} {
		t.Setenv(name, value)
	}
	tracer, err := Start(config.Tracing{Endpoint: c.URL + "/v1/traces", Probability: 1}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ctx, span := tracer.Server(t.Context(), "GET /", true)
	span.SetAttributes(attribute.String("url.path", "/forms/1"))
	child, clientSpan := tracer.Client(ctx, "GET")
	got := traceparent.FindStringSubmatch(Traceparent(child))
	if got == nil || got[1] != span.SpanContext().TraceID().String() || got[2] != clientSpan.SpanContext().SpanID().String() || got[2] == span.SpanContext().SpanID().String() {
		t.Errorf("서비스가 볼 부모 %q", Traceparent(child))
	}
	clientSpan.End()
	span.End()
	_, skipped := tracer.Server(t.Context(), "GET /health", false)
	if skipped.IsRecording() || !skipped.SpanContext().IsValid() {
		t.Error("내보내지 않을 요청도 추적 번호만 있어야 한다")
	}
	skipped.End()
	if err := tracer.Shutdown(t.Context()); err != nil {
		t.Error(err)
	}
	all := string(bytes.Join(c.bodies, nil))
	id := span.SpanContext().TraceID()
	if strings.Count(all, string(id[:])) != 2 || !strings.Contains(all, "expo-gateway") || !strings.Contains(all, "/forms/1") || strings.Contains(all, "leak") || strings.Contains(all, "other") {
		t.Errorf("내보낸 내용 %q", all)
	}
	if c.header.Get("X-Secret") != "" || c.header.Get("Content-Encoding") != "" {
		t.Errorf("환경 변수가 요청을 바꿨다: %v", c.header)
	}
}

func TestSamplingIsParentBased(t *testing.T) {
	c := newCollector(t, nil)
	tracer, err := Start(config.Tracing{Endpoint: c.URL + "/v1/traces", Probability: 0}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ctx, span := tracer.Server(t.Context(), "GET /", true)
	child, clientSpan := tracer.Client(ctx, "GET")
	if got := traceparent.FindStringSubmatch(Traceparent(child)); got == nil || got[3] != "00" || got[1] != span.SpanContext().TraceID().String() {
		t.Errorf("%q", Traceparent(child))
	}
	clientSpan.End()
	span.End()
	_ = tracer.Shutdown(t.Context())
	if len(c.bodies) != 0 {
		t.Error("표본이 아닌 span 을 내보냈다")
	}
}

// 클라이언트의 추적은 ctx 에 들어 있어도 잇지 않는다.
func TestServerSpanIsAlwaysRoot(t *testing.T) {
	c := newCollector(t, nil)
	tracer, _ := Start(config.Tracing{Endpoint: c.URL + "/v1/traces", Probability: 1}, slog.New(slog.DiscardHandler))
	defer tracer.Shutdown(t.Context())
	parent := trace.NewSpanContext(trace.SpanContextConfig{TraceID: trace.TraceID{1}, SpanID: trace.SpanID{1}, TraceFlags: trace.FlagsSampled, Remote: true})
	for _, tr := range []*Tracer{tracer, nil} {
		_, span := tr.Server(trace.ContextWithSpanContext(t.Context(), parent), "GET /", true)
		if span.SpanContext().TraceID() == parent.TraceID() {
			t.Error("받은 추적에 이어 붙였다")
		}
	}
}

// 답하지 않는 수집기가 요청을 붙잡거나 종료를 늦추면 안 되고, 실패는 로그로 남아야 한다.
func TestSlowCollectorDoesNotBlock(t *testing.T) {
	release := make(chan struct{})
	c := newCollector(t, func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	defer waitForProcessor(t) // 남은 고루틴이 다음 테스트의 로그에 쓴다
	defer close(release)
	log, out := newLog()
	tracer, err := Start(config.Tracing{Endpoint: c.URL + "/v1/traces", Probability: 1}, log)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	for range 10_000 { // 큐(2048)보다 많다
		_, span := tracer.Server(context.Background(), "GET /", true)
		span.End()
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("span 을 끝내는 데 %v 걸렸다", took)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	start = time.Now()
	if err := tracer.Shutdown(ctx); err == nil {
		t.Error("내보내지 못했는데 오류가 없다")
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("종료에 %v 걸렸다", took)
	}
	if !strings.Contains(out.String(), `"module":"OpenTelemetry"`) {
		t.Errorf("끝내지 못한 내보내기가 로그에 없다: %q", out)
	}
}

func TestExportFailureIsLogged(t *testing.T) {
	c := newCollector(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadRequest) })
	log, out := newLog()
	tracer, _ := Start(config.Tracing{Endpoint: c.URL + "/v1/traces", Probability: 1}, log)
	_, span := tracer.Server(t.Context(), "GET /", true)
	span.End()
	_ = tracer.Shutdown(t.Context())
	if !strings.Contains(out.String(), `"level":"ERROR"`) || !strings.Contains(out.String(), `"module":"OpenTelemetry"`) {
		t.Errorf("로그 %q", out)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// 죽은 수집기는 한 묶음 안에 로그로 드러나야 한다. SDK 의 기본 재시도는 30초 동안 아무것도 남기지 않는다.
func TestDeadCollectorIsLoggedSoon(t *testing.T) {
	c := newCollector(t, nil)
	c.Close()
	logged := make(chan string, 1)
	log := slog.New(slog.NewJSONHandler(writerFunc(func(p []byte) (int, error) {
		select {
		case logged <- string(p):
		default:
		}
		return len(p), nil
	}), nil))
	tracer, _ := Start(config.Tracing{Endpoint: c.URL + "/v1/traces", Probability: 1}, log)
	for range 512 { // 한 묶음을 채우면 5초를 기다리지 않는다
		_, span := tracer.Server(t.Context(), "GET /", true)
		span.End()
	}
	select {
	case line := <-logged:
		if !strings.Contains(line, `"module":"OpenTelemetry"`) {
			t.Error(line)
		}
	case <-time.After(3 * time.Second):
		t.Error("3초 안에 로그가 없다")
	}
	_ = tracer.Shutdown(t.Context())
}

// syncBuffer 는 SDK 의 고루틴이 쓰는 동안에도 읽을 수 있다.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func newLog() (*slog.Logger, *syncBuffer) {
	out := &syncBuffer{}
	return slog.New(slog.NewJSONHandler(out, nil)), out
}

// waitForProcessor 는 Shutdown 이 기다리지 못한 SDK 의 고루틴이 끝날 때까지 기다린다.
func waitForProcessor(t *testing.T) {
	stacks := make([]byte, 1<<20)
	for range 500 {
		if !bytes.Contains(stacks[:runtime.Stack(stacks, true)], []byte("batchSpanProcessor")) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("SDK 의 고루틴이 끝나지 않았다\n%s", stacks[:runtime.Stack(stacks, true)])
}

// export 는 span 하나를 내보내고 남은 로그를 돌려준다.
func export(t *testing.T, c *collector) string {
	log, out := newLog()
	tracer, err := Start(config.Tracing{Endpoint: c.URL + "/v1/traces", Probability: 1}, log)
	if err != nil {
		t.Fatal(err)
	}
	_, span := tracer.Server(t.Context(), "GET /", true)
	span.End()
	_ = tracer.Shutdown(t.Context())
	return out.String()
}

// 리다이렉트를 따라가면 302 는 GET 이 되어 span 이 조용히 사라지고, 307 은 같은 묶음을 10번 보낸다.
func TestCollectorRedirectIsAFailure(t *testing.T) {
	for _, status := range []int{http.StatusFound, http.StatusTemporaryRedirect} {
		var calls atomic.Int32
		c := newCollector(t, func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1); r.Method == http.MethodPost {
				http.Redirect(w, r, "/v1/traces", status)
			}
		})
		if out := export(t, c); calls.Load() != 1 || !strings.Contains(out, strconv.Itoa(status)) {
			t.Errorf("%d: 요청 %d번, 로그 %q", status, calls.Load(), out)
		}
	}
}

func TestCollectorErrorTextIsLimited(t *testing.T) {
	c := newCollector(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, strings.Repeat("가", 1<<20))
	})
	if out := export(t, c); !strings.Contains(out, "400 Bad Request") || len(out) > 1000 || !utf8.ValidString(out) || strings.Contains(out, `\ufffd`) {
		t.Errorf("로그 %d바이트 %.300s", len(out), out)
	}
}

// failing 은 span 을 받지 않았는데 끝내지 못하는 processor 다. 종료 시간을 다 쓴 SDK 가 그렇다.
type failing struct{ sdktrace.SpanProcessor }

func (failing) Shutdown(context.Context) error { return context.DeadlineExceeded }

func TestShutdownWithoutSpansDoesNotClaimLoss(t *testing.T) {
	log, out := newLog()
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) { log.Error(err.Error()) }))
	_ = New(failing{}, 0).Shutdown(t.Context())
	if got := out.String(); !strings.Contains(got, "any spans still waiting are dropped") {
		t.Errorf("%s", got)
	}
}
