package gateway

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"gateway-go/internal/config"
	"gateway-go/internal/logging"
	"gateway-go/internal/metrics"
	"gateway-go/internal/tracing"
	"gateway-go/internal/upstream"
)

var traceparent = regexp.MustCompile(`^00-([0-9a-f]{32})-([0-9a-f]{16})-01$`)

// observed 는 요청 기록을 모두 켠 fixture 다.
type observed struct {
	*fixture
	telemetry Telemetry
	spans     *tracetest.InMemoryExporter
}

func observe(t *testing.T, hosts ...host) *observed {
	log, spans := &syncBuffer{}, tracetest.NewInMemoryExporter()
	telemetry := Telemetry{Metrics: metrics.New(), Tracer: tracing.New(sdktrace.NewSimpleSpanProcessor(spans), 1), AccessLog: true}
	return &observed{newObservedFixture(t, log, logging.New(log, slog.LevelInfo), telemetry, hosts...), telemetry, spans}
}

type line = map[string]any

// lines 는 module 의 줄만 돌려준다. 모든 줄이 JSON 이고 traceId 를 갖는지도 본다.
func (o *observed) lines(module string) []line {
	o.t.Helper()
	var found []line
	for raw := range strings.Lines(o.log.String()) {
		var l line
		if err := json.Unmarshal([]byte(raw), &l); err != nil {
			o.t.Fatalf("JSON 이 아닌 줄 %q", raw)
		}
		if id, _ := l["traceId"].(string); len(id) != 32 {
			o.t.Errorf("traceId 가 없는 줄 %s", raw)
		}
		if l["module"] == module || (module == "Proxy" && l["module"] == "app") { // fixture 의 forward 는 module 이 없다
			found = append(found, l)
		}
	}
	return found
}

// wantOne 은 요청 하나가 끝난 뒤 접근 로그, 메트릭, 서버 span 이 하나씩이고 상태가 같은지 본다.
func (o *observed) wantOne(name, message, level string, status int) line {
	o.t.Helper()
	synctest.Wait()
	access := o.lines("HttpAccess")
	if len(access) != 1 || access[0]["message"] != message || access[0]["level"] != level {
		o.t.Fatalf("%s: 접근 로그 %v, want %s %q", name, access, level, message)
	}
	method, _, _ := strings.Cut(message, " ")
	o.wantSeries(fmt.Sprintf(`gateway_http_requests_total{app="app",method=%q,status="%d"} 1`, method, status))
	if got := strings.Count(scrape(o.telemetry.Metrics), "\ngateway_http_requests_total{"); got != 1 {
		o.t.Errorf("%s: 요청 시계열 %d개", name, got)
	}
	servers := 0
	for _, span := range o.spans.GetSpans() {
		if span.SpanKind.String() == "server" {
			servers++
			if got := attributes(span)["http.response.status_code"]; got != fmt.Sprint(status) || span.SpanContext.TraceID().String() != access[0]["traceId"] {
				o.t.Errorf("%s: span 상태 %s, 추적 %s, 로그 %v", name, got, span.SpanContext.TraceID(), access[0])
			}
		}
	}
	if servers != 1 {
		o.t.Errorf("%s: 서버 span %d개", name, servers)
	}
	return access[0]
}

func scrape(m *metrics.Metrics) string {
	w := httptest.NewRecorder()
	m.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	return w.Body.String()
}

func (o *observed) wantSeries(want ...string) {
	o.t.Helper()
	got := strings.Split(scrape(o.telemetry.Metrics), "\n")
	for _, series := range want {
		if !slices.Contains(got, series) {
			o.t.Errorf("없는 시계열 %s", series)
		}
	}
}

func attributes(span tracetest.SpanStub) map[string]string {
	all := map[string]string{}
	for _, attribute := range span.Attributes {
		all[string(attribute.Key)] = attribute.Value.Emit()
	}
	return all
}

// ---- access-log.e2e-spec.ts, metrics.e2e-spec.ts ----

func TestEveryRequestIsRecordedOnce(t *testing.T) {
	truncated := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		begin(w)
		panic(http.ErrAbortHandler)
	}
	leave := func(conn net.Conn, _ *bufio.Reader) { synctest.Wait(); conn.Close() }
	readAll := func(_ net.Conn, reader *bufio.Reader) { _, _, _ = read(reader) }
	for name, tc := range map[string]struct {
		raw     string
		handle  http.HandlerFunc
		client  func(net.Conn, *bufio.Reader)
		message string
		level   string
		status  int
		failure string // 서비스 장애 로그의 message
	}{
		"정상":            {get, ok, readAll, "GET /x status: 200 (0ms) -> app", "INFO", 200, ""},
		"쿼리는 뺀다":        {"GET /x?phone=010 HTTP/1.1\r\nHost: a\r\n\r\n", ok, readAll, "GET /x status: 200 (0ms) -> app", "INFO", 200, ""},
		"서비스의 4xx":      {get, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(404) }, readAll, "GET /x status: 404 (0ms) -> app", "WARN", 404, ""},
		"서비스의 5xx":      {get, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }, readAll, "GET /x status: 500 (0ms) -> app", "ERROR", 500, ""},
		"HEAD":          {"HEAD /x HTTP/1.1\r\nHost: a\r\nConnection: close\r\n\r\n", ok, func(_ net.Conn, reader *bufio.Reader) { _, _ = io.ReadAll(reader) }, "HEAD /x status: 200 (0ms) -> app", "INFO", 200, ""},
		"답이 오기 전에 떠남":   {get, hang, leave, "GET /x status: 499 (0ms) -> app", "ERROR", 499, ""},
		"업로드 중에 떠남":     {bigHead + "x", hang, leave, "POST /x status: 499 (0ms) -> app", "ERROR", 499, ""},
		"작은 본문을 보내다 떠남": {strings.TrimSuffix(post, "i"), ok, leave, "POST /x status: 499 (0ms) -> app", "ERROR", 499, ""},
		"깨진 chunk":      {"POST /x HTTP/1.1\r\nHost: a\r\nTransfer-Encoding: chunked\r\n\r\nzz\r\n", ok, readAll, "POST /x status: 400 (0ms) -> app", "WARN", 400, ""},
		"SSE 를 받다 떠남": {get, func(w http.ResponseWriter, r *http.Request) { begin(w); <-r.Context().Done() }, func(conn net.Conn, reader *bufio.Reader) {
			_, _ = http.ReadResponse(reader, nil)
			time.Sleep(3 * time.Second)
			conn.Close()
		}, "GET /x status: 499 (3000ms) -> app", "ERROR", 499, ""},
		"응답이 중간에 끊김":  {get, truncated, readAll, "GET /x status: 499 (1ms) -> app", "ERROR", 499, "upstream_error"},
		"답이 없음":       {get, hang, readAll, "GET /x status: 504 (60000ms) -> app", "ERROR", 504, "upstream_timeout"},
		"응답 중에 멈춤":    {get, func(w http.ResponseWriter, r *http.Request) { begin(w); <-r.Context().Done() }, readAll, "GET /x status: 499 (60000ms) -> app", "ERROR", 499, "upstream_stalled"},
		"업로드가 끝나지 않음": {bigHead + "x", ok, readAll, "POST /x status: 408 (300000ms) -> app", "WARN", 408, ""},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				o := observe(t, service(t, tc.handle))
				conn, reader := o.dial()
				go func() { _, _ = io.WriteString(conn, tc.raw) }()
				tc.client(conn, reader)
				time.Sleep(settle)
				o.wantOne(name, tc.message, tc.level, tc.status)
				failures := o.lines("Proxy")
				if (tc.failure == "" && len(failures) != 0) || (tc.failure != "" && (len(failures) != 1 || failures[0]["message"] != tc.failure)) {
					t.Errorf("장애 로그 %v, want %q", failures, tc.failure)
				}
				for _, span := range o.spans.GetSpans() {
					if span.SpanKind.String() == "client" && tc.status == 499 && attributes(span)["http.response.status_code"] == "200" && (span.Status.Code == codes.Error) != (tc.failure != "") {
						t.Errorf("서비스로 보낸 span 의 상태 %v, 장애 %q", span.Status, tc.failure)
					}
				}
				o.wantFree()
			})
		})
	}
}

func TestHandlerPanicIsRecorded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := observe(t)
		logger := logging.New(o.log, slog.LevelInfo)
		handler := enter(map[string]string{"/": app}, &observer{o.telemetry, logger, nil}, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom\nline") }))
		listener := newPipeListener()
		server := NewServer(handler, logger)
		go func() { _ = server.Serve(listener) }()
		defer server.Close()
		conn, _ := listener.dial(t.Context())
		_, _ = io.WriteString(conn, get)
		if rest, _ := io.ReadAll(conn); len(rest) != 0 {
			t.Errorf("답 %q", rest)
		}
		o.wantOne("panic", "GET /x status: 500 (0ms) -> app", "ERROR", 500)
		got := o.lines("Server")
		if len(got) != 1 || got[0]["message"] != "Request handler panicked: boom\nline" || !strings.Contains(fmt.Sprint(got[0]["stack_trace"]), "TestHandlerPanicIsRecorded") {
			t.Errorf("panic 로그 %v", got)
		}
	})
}

// ---- 게이트웨이가 직접 답하는 요청 ----

func TestGatewayAnswersAreRecorded(t *testing.T) {
	up := newStub(t, nil)
	var log syncBuffer
	m := metrics.New()
	addr := startObserved(t, `["/open", "/forms", "/health"]`, instances(up.instance()), logging.New(&log, slog.LevelInfo), Telemetry{Metrics: m, AccessLog: true}, &config.Docs{Services: []config.DocsService{{URL: "/forms/v3/api-docs"}}})
	for raw, want := range map[string]struct{ message, series string }{
		"GET /forms":                       {"GET /forms status: 200 -> expo-form-server", `app="expo-form-server",method="GET",status="200"`},
		"GET /open/none":                   {"GET /open/none status: 404", `app="unmatched",method="GET",status="404"`},
		"GET /secret?q=SECRET":             {"GET /secret status: 401", `app="unmatched",method="GET",status="401"`},
		"GET /auth/a":                      {"GET /auth/a status: 401 -> expo-auth-server", `app="expo-auth-server",method="GET",status="401"`},
		"GET /forms/internal/x":            {"GET /forms/internal/x status: 404 -> expo-form-server", `app="expo-form-server",method="GET",status="404"`},
		"GET /forms/%ff?q=SECRET":          {"GET /forms/%ff status: 400 -> expo-form-server", `app="expo-form-server",method="GET",status="400"`},
		"GET /forms/\xe2\x80\xae?q=SECRET": {"GET /forms/? status: 400 -> expo-form-server", `app="expo-form-server",method="GET",status="400"`},
		"OPTIONS *":                        {"OPTIONS * status: 404", `app="unmatched",method="OPTIONS",status="404"`},
		"PURGE /open/a":                    {"PURGE /open/a status: 404", `app="unmatched",method="OTHER",status="404"`},
		"GET http://h/open/b?token=x":      {"GET /open/b status: 404", `app="unmatched",method="GET",status="404"`},
		"POST /ready":                      {"POST /ready status: 401", `app="unmatched",method="POST",status="401"`},
		"GET http:user:SECRET@h/x":         {"GET ? status: 401", `app="unmatched",method="GET",status="401"`},
		"GET /health":                      {"", `app="gateway",method="GET",status="200"`},
		"GET /health/x":                    {"", `app="gateway",method="GET",status="404"`},
		"HEAD /ready":                      {"", `app="gateway",method="HEAD",status="200"`},
		"GET /docs/x":                      {"", `app="gateway",method="GET",status="401"`},
		"GET /forms/v3/api-docs":           {"", `app="expo-form-server",method="GET",status="200"`},
	} {
		log.take()
		before := scrape(m)
		method, target, _ := strings.Cut(raw, " ")
		res, _ := send(t, addr, req(method, target))
		if res == nil || len(res.Header["X-Trace-Id"]) != 1 {
			t.Errorf("%s: X-Trace-Id 가 없다: %v", raw, res)
			continue
		}
		out := log.wait(want.message != "")
		got := regexp.MustCompile(` \(\d+ms\)`).ReplaceAllString(out, "")
		if want.message == "" && out != "" || want.message != "" && (strings.Count(got, "\n") != 1 || !strings.Contains(got, `"message":"`+want.message+`"`) || !strings.Contains(got, `"traceId":"`+res.Header.Get("X-Trace-Id")+`"`)) {
			t.Errorf("%s: 로그 %q, want %q", raw, got, want.message)
		}
		if strings.Contains(out, "SECRET") {
			t.Errorf("%s: 쿼리가 로그에 있다: %s", raw, out)
		}
		for range 100 { // 응답을 받은 뒤에 센다
			if count(before, want.series) != count(scrape(m), want.series) {
				break
			}
			time.Sleep(time.Millisecond)
		}
		if count(before, want.series)+1 != count(scrape(m), want.series) {
			t.Errorf("%s: %s 가 1 늘지 않았다", raw, want.series)
		}
	}
	if body := scrape(m); strings.Contains(body, "/forms") || strings.Contains(body, "PURGE") {
		t.Error("라벨에 경로나 메서드 원문이 있다")
	}
}

func startObserved(t *testing.T, publicPaths string, lookup upstream.LookupFunc, log *slog.Logger, telemetry Telemetry, docs *config.Docs) string {
	t.Helper()
	cfg := gatewayConfig(t, publicPaths)
	cfg.Docs = docs
	handler, err := New(cfg, lookup, log, telemetry)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(nil)
	server.Config = NewServer(handler, log)
	server.Start()
	t.Cleanup(server.Close)
	return server.Listener.Addr().String()
}

func count(body, labels string) int {
	var n int
	for l := range strings.Lines(body) {
		if rest, ok := strings.CutPrefix(l, "gateway_http_requests_total{"+labels+"} "); ok {
			_, _ = fmt.Sscan(rest, &n)
		}
	}
	return n
}

func (b *syncBuffer) take() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Reset()
}

// wait 은 응답을 받은 뒤 쓰이는 줄을 잠깐 기다린다.
func (b *syncBuffer) wait(some bool) string {
	for range 100 {
		if !some || b.String() != "" {
			break
		}
		time.Sleep(time.Millisecond)
	}
	return b.String()
}

func TestAccessLogCanBeTurnedOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := observe(t, service(t, ok))
		o.log.take()
		log := &syncBuffer{}
		off := newObservedFixture(t, log, logging.New(log, slog.LevelInfo), Telemetry{Metrics: metrics.New()}, service(t, ok))
		off.want("꺼짐", 200, "ok")(off.ask(get))
		if synctest.Wait(); log.String() != "" {
			t.Errorf("%s", log)
		}
	})
}

// ---- upstream-failure-log 의 필드 ----

func TestFailureLine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := observe(t, refused, refused)
		o.want("거부", 502, badGateway)(o.ask("GET /x/1?phone=010 HTTP/1.1\r\nHost: a\r\nAuthorization: Bearer secret\r\n\r\n"))
		o.wantOne("거부", "GET /x/1 status: 502 (0ms) -> app", "ERROR", 502)
		got := o.lines("Proxy")
		failures := slices.DeleteFunc(slices.Clone(got), func(l line) bool { return l["level"] != "ERROR" })
		if len(failures) != 1 || len(got) != 3 { // 격리 2줄과 장애 1줄
			t.Fatalf("로그 %v", got)
		}
		l := failures[0]
		delete(l, "@timestamp")
		delete(l, "traceId")
		text, _ := json.Marshal(l)
		if want := `{"app":"app","client":{},"elapsedMs":0,"error":"ECONNREFUSED","level":"ERROR","message":"upstream_error","method":"GET","module":"app","service":"expo-gateway","status":502,"target":"http://10.0.0.2:2","upstream":{},"url":"/x/1"}`; string(text) != want {
			t.Errorf("%s\nwant %s", text, want)
		}
		if strings.Contains(o.log.String(), "phone") || strings.Contains(o.log.String(), "secret") {
			t.Errorf("쿼리나 토큰이 로그에 있다: %s", o.log)
		}
		o.wantSeries(`gateway_upstream_retries_total{app="app"} 1`, `gateway_upstream_connect_failures_total{app="app",reason="refused"} 2`)
		clients := slices.DeleteFunc(o.spans.GetSpans(), func(s tracetest.SpanStub) bool { return s.SpanKind.String() != "client" })
		if len(clients) != 2 || clients[0].Status.Code != codes.Error || attributes(clients[0])["error.type"] != "ECONNREFUSED" || attributes(clients[0])["server.address"] == attributes(clients[1])["server.address"] {
			t.Errorf("시도마다 span 하나: %v", clients)
		}
	})
}

// 두 연결의 주소가 모두 있어야 게이트웨이 양쪽의 패킷 기록과 맞춰 볼 수 있다(#9).
func TestFailureLineHasBothConnections(t *testing.T) {
	up := newStub(t, func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	var log syncBuffer
	addr := startObserved(t, `["/forms"]`, instances(up.instance()), logging.New(&log, slog.LevelInfo), Telemetry{Metrics: metrics.New()}, nil)
	conn, reader := dial(t, addr)
	_, _ = io.WriteString(conn, req("GET", "/forms"))
	if status, _, _ := read(reader); status != 502 {
		t.Fatalf("%d", status)
	}
	var got struct {
		Error, Module    string
		Client, Upstream addresses
	}
	if err := json.Unmarshal([]byte(log.wait(true)), &got); err != nil {
		t.Fatal(err)
	}
	if got.Module != "Proxy" || got.Error != "ECONNRESET" || got.Client != addressesOf(conn.RemoteAddr(), conn.LocalAddr().String()) || got.Upstream.LocalPort == 0 || got.Upstream.RemotePort != up.instance().Port {
		t.Errorf("%+v", got)
	}
}

// 답이 없는 SYN 도 로컬 포트로 찾을 수 있어야 한다.
func TestLocalAddressOfConnectingSocket(t *testing.T) {
	up := newStub(t, nil)
	var socket syscall.RawConn
	conn, err := (&net.Dialer{Control: func(_, _ string, c syscall.RawConn) error { socket = c; return nil }}).Dial("tcp", up.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if got := localAddress(socket); got == nil || got.String() != conn.LocalAddr().String() {
		t.Errorf("%v, want %v", got, conn.LocalAddr())
	}
	conn.Close()
	if got := localAddress(socket); got != nil {
		t.Errorf("닫힌 소켓: %v", got)
	}
}

func TestErrorCodeNeverRepeatsUpstreamText(t *testing.T) {
	for want, err := range map[string]error{
		"idle timeout":             fmt.Errorf("x: %w", errUpstreamTimeout),
		"upstream connect timeout": &net.OpError{Op: "dial", Err: os.ErrDeadlineExceeded},
		"EHOSTUNREACH":             dialError(syscall.EHOSTUNREACH),
		"ECONNRESET":               fmt.Errorf("%w before a response: %w", errUpstreamClosed, io.EOF),
		"malformed response":       errors.New(`malformed HTTP status code "secret"`),
		"unexpected failure (*errors.errorString)": errors.New("secret"),
	} {
		if got := errorCode(err); got != want {
			t.Errorf("%v: %q, want %q", err, got, want)
		}
	}
}

// ---- trace-context.middleware.spec.ts, upstream 이 보는 부모 ----

func TestTrace(t *testing.T) {
	const forged = "4bf92f3577b34da6a3ce929d0e0e4736"
	raw := "GET /x?q=secret HTTP/1.1\r\nHost: a\r\nTraceparent: 00-" + forged + "-00f067aa0ba902b7-01\r\nTracestate: a=b\r\n\r\n"
	for name, export := range map[string]bool{"내보냄": true, "내보내지 않음": false} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var header http.Header
				o := observe(t, service(t, func(w http.ResponseWriter, r *http.Request) {
					header = r.Header
					w.Header().Set("X-Trace-Id", "from-upstream")
					ok(w, r)
				}))
				f := o.fixture
				if !export {
					f = newObservedFixture(t, o.log, logging.New(o.log, slog.LevelInfo), Telemetry{Metrics: o.telemetry.Metrics, AccessLog: true}, service(t, func(w http.ResponseWriter, r *http.Request) { header = r.Header; ok(w, r) }))
				}
				conn, reader := f.dial()
				_, _ = io.WriteString(conn, raw)
				res, err := http.ReadResponse(reader, nil)
				if err != nil {
					t.Fatal(err)
				}
				_, _ = io.ReadAll(res.Body)
				synctest.Wait()
				id := res.Header.Values("X-Trace-Id")
				parent := traceparent.FindStringSubmatch(header.Get("Traceparent"))
				if len(id) != 1 || parent == nil || parent[1] != id[0] || id[0] == forged || header.Get("Tracestate") != "" || o.lines("HttpAccess")[0]["traceId"] != id[0] {
					t.Fatalf("X-Trace-Id %q, 서비스가 받은 %q", id, header)
				}
				spans := o.spans.GetSpans()
				if !export {
					if len(spans) != 0 {
						t.Errorf("span %v", spans)
					}
					return
				}
				if len(spans) != 2 {
					t.Fatalf("span %d개", len(spans))
				}
				client, server := spans[0], spans[1] // 먼저 끝난 순서
				if client.SpanContext.SpanID().String() != parent[2] || client.Parent.SpanID() != server.SpanContext.SpanID() || server.Parent.IsValid() || server.SpanContext.TraceID().String() != id[0] {
					t.Errorf("부모 관계가 틀렸다: %v %v", client, server)
				}
				if a := attributes(server); server.Name != "GET /" || a["url.path"] != "/x" || a["http.request.method"] != "GET" || a["http.response.status_code"] != "200" || a["http.route"] != "/" {
					t.Errorf("서버 span %s %v", server.Name, a)
				}
				if a := attributes(client); client.Name != "GET" || a["url.full"] != "http://10.0.0.1:1/x" || a["server.address"] != "10.0.0.1" || a["http.response.status_code"] != "200" {
					t.Errorf("클라이언트 span %s %v", client.Name, a)
				}
				if text := fmt.Sprint(spans); strings.Contains(text, "secret") {
					t.Error("span 에 쿼리가 있다")
				}
			})
		})
	}
}

func TestStatusChecksHaveNoSpan(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := observe(t, service(t, ok))
		_, _, _ = o.ask("GET /ready HTTP/1.1\r\nHost: a\r\n\r\n")
		_, _, _ = o.ask("GET /health HTTP/1.1\r\nHost: a\r\n\r\n") // fixture 에는 health 단계가 없어 서비스로 간다
		synctest.Wait()
		for _, span := range o.spans.GetSpans() {
			if span.SpanKind.String() == "server" {
				t.Errorf("span %s", span.Name)
			}
		}
	})
}

// 재시도해도 첫 인스턴스를 고른 때부터 응답 헤더가 올 때까지다. 연결 제한 2초와 서비스의 1초를 더한다.
func TestUpstreamDuration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := observe(t, blackhole, service(t, func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(time.Second)
			begin(w)
			time.Sleep(time.Minute / 2) // 본문을 보내는 시간은 넣지 않는다
		}))
		for range 2 {
			_, _, _ = o.ask(get)
		}
		o.wantSeries(`gateway_upstream_duration_seconds_count{app="app"} 2`, `gateway_upstream_duration_seconds_sum{app="app"} 6`, `gateway_upstream_quarantined_instances{app="app"} 1`)
	})
}

// 강제로 닫은 요청도 프로세스가 끝나기 전에 기록된다.
func TestRequestsCutByShutdownAreRecorded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := observe(t, service(t, hang))
		conn, _ := o.dial()
		_, _ = io.WriteString(conn, get)
		synctest.Wait()
		close(o.stop)
		<-o.stopped
		found := false
		for raw := range strings.Lines(o.log.String()) {
			found = found || strings.Contains(raw, "GET /x status: 499 (8000ms) -> app")
		}
		if !found {
			t.Errorf("로그 %s", o.log)
		}
	})
}

// 응답을 시작한 뒤에 클라이언트의 본문이 깨지거나 300초를 넘기면 서비스 장애가 아니다. 서비스의 응답이 깨지면 장애다.
func TestFaultAfterResponseStarted(t *testing.T) {
	early := func(w http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(w).EnableFullDuplex()
		begin(w)
		go func() { _, _ = io.Copy(io.Discard, r.Body) }()
		for r.Context().Err() == nil { // 계속 보내서 60초 제한이 300초 제한보다 먼저 오지 않게 한다
			_, _ = io.WriteString(w, "x")
			_ = http.NewResponseController(w).Flush()
			time.Sleep(time.Second)
		}
	}
	const chunked = "POST /x HTTP/1.1\r\nHost: a\r\nTransfer-Encoding: chunked\r\n\r\n1\r\nx\r\n"
	broken := func(w http.ResponseWriter, _ *http.Request) {
		conn, _, _ := http.NewResponseController(w).Hijack()
		_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n1\r\nx\r\n")
		time.Sleep(time.Millisecond)
		_, _ = io.WriteString(conn, "zz\r\n")
		conn.Close()
	}
	for name, tc := range map[string]struct {
		first, rest string
		handle      http.HandlerFunc
		failures    int
	}{
		"클라이언트의 깨진 chunk": {chunked, "zz\r\n", early, 0},
		"요청 제한 시간":        {chunked, "", early, 0},
		"서비스의 깨진 chunk":   {get, "", broken, 1},
		"업로드 중 서비스가 깨짐":   {chunked, "", broken, 1},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				o := observe(t, service(t, tc.handle))
				conn, reader := o.dial()
				_, _ = io.WriteString(conn, tc.first)
				res, err := http.ReadResponse(reader, nil)
				if err != nil {
					t.Fatal(err)
				}
				go func() { _, _ = io.WriteString(conn, tc.rest) }()
				_, _ = io.ReadAll(res.Body)
				time.Sleep(settle)
				if got := o.lines("Proxy"); len(got) != tc.failures {
					t.Errorf("장애 로그 %v, want %d줄", got, tc.failures)
				}
				clients := 0
				for _, span := range o.spans.GetSpans() {
					if span.SpanKind.String() == "client" {
						if clients++; (span.Status.Code == codes.Error) != (tc.failures > 0) {
							t.Errorf("서비스로 보낸 span %v", span.Status)
						}
					}
				}
				if clients != 1 {
					t.Errorf("서비스로 보낸 span %d개", clients)
				}
				o.wantFree()
			})
		})
	}
}

// 서비스의 101 은 클라이언트에 502 가 된다. 장애 로그도 502 여야 한다.
func TestSwitchingProtocolsIsLoggedAs502(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := observe(t, service(t, func(w http.ResponseWriter, _ *http.Request) {
			conn, _, _ := http.NewResponseController(w).Hijack()
			_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: x\r\n\r\n")
			conn.Close()
		}))
		o.want("101", 502, badGateway)(o.ask(get))
		if got := o.lines("Proxy"); len(got) != 1 || got[0]["status"] != 502.0 {
			t.Errorf("장애 로그 %v", got)
		}
	})
}
