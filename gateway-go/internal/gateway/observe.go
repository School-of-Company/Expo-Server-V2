package gateway

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"gateway-go/internal/config"
	"gateway-go/internal/metrics"
	"gateway-go/internal/request"
	"gateway-go/internal/tracing"
)

// statusClientLeft 는 응답을 다 받기 전에 떠난 클라이언트를 기록하는 값이다(nginx 의 관례). 클라이언트에 보내지는 않는다.
const statusClientLeft = 499

// Telemetry 는 요청을 기록할 곳이다.
type Telemetry struct {
	Metrics   *metrics.Metrics
	Tracer    *tracing.Tracer // nil 이면 span 을 내보내지 않는다
	AccessLog bool
}

// observer 는 요청마다 추적을 시작하고, 끝나면 로그 한 줄, 메트릭, span 을 남긴다.
type observer struct {
	Telemetry
	log  *slog.Logger
	docs *config.Docs
}

// observation 은 요청 하나의 기록이다.
type observation struct {
	*observer
	request   *http.Request
	view      *request.View
	response  *response
	span      trace.Span
	startedAt time.Time
}

// begin 은 새 추적을 담은 요청을 돌려준다. 받은 traceparent 는 보지 않는다. 뒤이어 end 를 defer 해야 한다.
func (o *observer) begin(w *response, r *http.Request, view *request.View) (*http.Request, *observation) {
	// 상태 확인 요청은 계속 오므로 span 을 만들지 않는다.
	ctx, span := o.Tracer.Server(r.Context(), spanMethod(r.Method)+" /", view.Path != "/health" && !isReady(r, view))
	r = r.WithContext(ctx)
	w.traceID = span.SpanContext().TraceID().String()
	if span.IsRecording() {
		local, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
		client := addressesOf(local, r.RemoteAddr)
		span.SetAttributes(append(methodAttributes(r.Method),
			attribute.String("http.route", "/"), // 모든 경로를 한 곳에서 받는다
			attribute.String("url.scheme", "http"),
			attribute.String("url.path", loggedPath(view)),
			attribute.String("network.protocol.version", strconv.Itoa(r.ProtoMajor)+"."+strconv.Itoa(r.ProtoMinor)),
			attribute.String("client.address", client.RemoteAddress),
			attribute.String("network.peer.address", client.RemoteAddress),
			attribute.Int("network.peer.port", client.RemotePort),
			attribute.String("server.address", client.LocalAddress),
			attribute.Int("server.port", client.LocalPort),
		)...)
	}
	return r, &observation{o, r, view, w, span, time.Now()}
}

// end 는 요청 하나에 정확히 한 번 기록한다. defer 로 불러야 panic 으로 끝난 요청도 기록한다.
func (o *observation) end() {
	took, status := time.Since(o.startedAt), cmp.Or(o.response.status, http.StatusOK)
	reason := recover()
	switch {
	case reason != nil && reason != http.ErrAbortHandler:
		status = http.StatusInternalServerError
		o.log.ErrorContext(o.request.Context(), fmt.Sprintf("Request handler panicked: %v", reason), "module", "Server", "stack_trace", string(debug.Stack()))
		reason = http.ErrAbortHandler // 이미 남겼다. net/http 가 다시 남기지 않고 연결만 끊는다
	case reason != nil, o.view.ClientLeft, o.response.failed:
		status = statusClientLeft
	}

	path, app := o.view.Path, o.view.App
	owned := request.HasPrefix(path, "/health") || isReady(o.request, o.view)
	if owned || (o.docs != nil && isDocs(path)) {
		app = "gateway"
	}
	o.Metrics.Request(o.request.Method, status, app, took)
	if o.AccessLog && !owned && !isDocs(path) && !o.isDocsSource(path) {
		o.logAccess(status, took)
	}
	if o.span.IsRecording() {
		o.span.SetAttributes(attribute.Int("http.response.status_code", status))
		if status >= 500 {
			failSpan(o.span, strconv.Itoa(status), "")
		}
	}
	o.span.End()
	if reason != nil {
		panic(reason)
	}
}

// logAccess 는 NestJS 의 HttpAccessLogMiddleware 와 같은 줄을 쓴다. 쿼리와 헤더는 싣지 않는다.
func (o *observation) logAccess(status int, took time.Duration) {
	level := slog.LevelInfo
	switch {
	case status >= 500, status == statusClientLeft:
		level = slog.LevelError
	case status >= 400:
		level = slog.LevelWarn
	}
	message := fmt.Sprintf("%s %s status: %d (%dms)", o.request.Method, loggedPath(o.view), status, took.Round(time.Millisecond).Milliseconds())
	if o.view.App != "" {
		message += " -> " + o.view.App
	}
	o.log.Log(o.request.Context(), level, message, "module", "HttpAccess")
}

// isDocsSource 는 문서 화면이 읽는 서비스의 OpenAPI 경로인지 본다.
func (o *observer) isDocsSource(path string) bool {
	return o.docs != nil && slices.ContainsFunc(o.docs.Services, func(service config.DocsService) bool { return service.URL == path })
}

func isDocs(path string) bool { return request.HasPrefix(path, "/docs") }

// loggedPath 는 로그와 span 에 쓸 경로다. 비ASCII 바이트가 그대로 온 경로(400)는 화면의 글자 순서를 바꾸는 문자를 담을 수 있어 가린다.
// "/" 로 시작하지 않는 것은 경로가 아니다(`http:user:pw@host/x`). 비밀번호가 있을 수 있어 통째로 가린다.
func loggedPath(view *request.View) string {
	if !strings.HasPrefix(view.Path, "/") && view.Path != "*" {
		return "?"
	}
	return strings.Map(func(c rune) rune {
		if c >= utf8.RuneSelf {
			return '?'
		}
		return c
	}, view.Path)
}

// spanMethod 는 클라이언트가 만든 메서드 이름으로 span 의 종류가 늘지 않게 한다.
func spanMethod(method string) string {
	if isKnownMethod(method) {
		return method
	}
	return "HTTP"
}

func isKnownMethod(method string) bool {
	switch method {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "TRACE":
		return true
	}
	return false
}

func methodAttributes(method string) []attribute.KeyValue {
	if isKnownMethod(method) {
		return []attribute.KeyValue{attribute.String("http.request.method", method)}
	}
	return []attribute.KeyValue{attribute.String("http.request.method", "_OTHER"), attribute.String("http.request.method_original", method)}
}

func failSpan(span trace.Span, kind, description string) {
	span.SetAttributes(attribute.String("error.type", kind))
	span.SetStatus(codes.Error, description)
}

// addresses 는 연결 하나의 양쪽 주소다. 게이트웨이 양쪽에서 뜬 패킷 기록과 맞춰 볼 수 있다.
type addresses struct {
	LocalAddress  string `json:"localAddress,omitempty"`
	LocalPort     int    `json:"localPort,omitempty"`
	RemoteAddress string `json:"remoteAddress,omitempty"`
	RemotePort    int    `json:"remotePort,omitempty"`
}

func addressesOf(local net.Addr, remote string) (a addresses) {
	if local != nil {
		a.LocalAddress, a.LocalPort = splitAddress(local.String())
	}
	a.RemoteAddress, a.RemotePort = splitAddress(remote)
	return a
}

func splitAddress(s string) (string, int) {
	addr, err := netip.ParseAddrPort(s)
	if err != nil {
		return "", 0
	}
	return addr.Addr().Unmap().String(), int(addr.Port())
}

// logFailure 는 서비스 때문에 실패한 요청을 한 줄로 남긴다. 필드는 NestJS 의 upstream-failure-log.ts 와 같다.
func (x *exchange) logFailure(log *slog.Logger, r *http.Request, status int, err error) {
	message := "upstream_error"
	if errors.Is(err, errUpstreamTimeout) {
		message = "upstream_timeout"
		if x.status != 0 {
			message = "upstream_stalled" // 응답을 시작한 뒤에 멈췄다
		}
	}
	view := request.From(r)
	local, _ := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	log.ErrorContext(r.Context(), message,
		"status", cmp.Or(status, x.status), // status 가 0 이면 서비스의 상태를 이미 보냈다
		"method", r.Method,
		"url", loggedPath(view),
		"app", view.App,
		"target", "http://"+view.Target,
		"elapsedMs", time.Since(x.startedAt).Round(time.Millisecond).Milliseconds(),
		"error", errorCode(err),
		"client", addressesOf(local, r.RemoteAddr),
		"upstream", x.upstreamAddresses(),
	)
}

var errnoNames = map[syscall.Errno]string{
	syscall.ECONNREFUSED: "ECONNREFUSED", syscall.ECONNRESET: "ECONNRESET", syscall.ECONNABORTED: "ECONNABORTED", syscall.EPIPE: "EPIPE", syscall.ETIMEDOUT: "ETIMEDOUT",
	syscall.EHOSTUNREACH: "EHOSTUNREACH", syscall.ENETUNREACH: "ENETUNREACH", syscall.EHOSTDOWN: "EHOSTDOWN", syscall.ENETDOWN: "ENETDOWN",
	syscall.EMFILE: "EMFILE", syscall.ENFILE: "ENFILE", syscall.EADDRNOTAVAIL: "EADDRNOTAVAIL",
}

// errorCode 는 로그와 span 에 쓸 실패 이유다. 되도록 Node 와 같은 이름을 쓴다. 정해 둔 말만 쓴다. net/http 의 오류 글에는 서비스가
// 보낸 내용이 들어갈 수 있다.
func errorCode(err error) string {
	if errors.Is(err, errUpstreamTimeout) {
		return errUpstreamTimeout.Error()
	}
	if connectFailure(err) == "timeout" {
		return "upstream connect timeout"
	}
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		return cmp.Or(errnoNames[errno], errno.Error())
	}
	switch {
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, errUpstreamClosed):
		return "ECONNRESET" // Node 는 답 없이 닫힌 연결도 이 이름으로 알린다
	case errors.Is(err, context.Canceled):
		return "canceled"
	case strings.Contains(err.Error(), "malformed"):
		return "malformed response"
	}
	return fmt.Sprintf("unexpected failure (%T)", err)
}
