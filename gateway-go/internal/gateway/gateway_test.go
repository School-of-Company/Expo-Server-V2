package gateway

import (
	"bufio"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gateway-go/internal/config"
	"gateway-go/internal/eureka"
	"gateway-go/internal/metrics"
	"gateway-go/internal/upstream"
)

var key, _ = rsa.GenerateKey(rand.Reader, 2048)

// token 은 5분짜리 토큰을 만든다. claims 의 값이 nil 이면 그 클레임을 뺀다.
func token(claims map[string]any) string {
	now := time.Now().Unix()
	all := map[string]any{"sub": "user-1", "iat": now - 5, "exp": now + 295}
	for k, v := range claims {
		if all[k] = v; v == nil {
			delete(all, k)
		}
	}
	payload, _ := json.Marshal(all)
	input := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(input))
	sig, _ := rsa.SignPKCS1v15(nil, key, crypto.SHA256, digest[:])
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

// seen 은 서비스가 받은 요청이다.
type seen struct {
	target, host, body string
	header             http.Header
	trailer            http.Header
}

// stub 은 받은 요청을 기록하는 서비스다. handle 이 있으면 그 뒤의 응답을 맡긴다.
type stub struct {
	*httptest.Server
	mu     sync.Mutex
	got    []seen
	conns  atomic.Int32
	handle http.HandlerFunc
}

func newStub(t *testing.T, handle http.HandlerFunc) *stub {
	s := &stub{handle: handle}
	s.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.got = append(s.got, seen{r.Method + " " + r.RequestURI, r.Host, string(body), r.Header, r.Trailer})
		s.mu.Unlock()
		if s.handle != nil {
			s.handle(w, r)
		}
	}))
	s.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			s.conns.Add(1)
		}
	}
	s.Start()
	t.Cleanup(s.Close)
	return s
}

// take 는 기록을 꺼내고 비운다.
func (s *stub) take() []seen {
	s.mu.Lock()
	defer s.mu.Unlock()
	got := s.got
	s.got = nil
	return got
}

func (s *stub) instance() eureka.Instance {
	host, port, _ := net.SplitHostPort(s.Listener.Addr().String())
	n, _ := strconv.Atoi(port)
	return eureka.Instance{IPAddr: host, Port: n, Status: "UP"}
}

// start 는 실제와 같은 서버 설정으로 게이트웨이를 띄운다. 모든 앱이 instances 를 쓴다.
func start(t *testing.T, publicPaths string, lookup upstream.LookupFunc) string {
	t.Helper()
	return startWithLog(t, publicPaths, lookup, slog.New(slog.DiscardHandler))
}

func startWithLog(t *testing.T, publicPaths string, lookup upstream.LookupFunc, log *slog.Logger) string {
	t.Helper()
	return startObserved(t, publicPaths, lookup, log, Telemetry{Metrics: metrics.New()}, nil)
}

func gatewayConfig(t *testing.T, publicPaths string) *config.Config {
	t.Helper()
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	body, _ := json.Marshal(map[string]any{
		"jwt":         map[string]string{"publicKey": string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))},
		"eureka":      map[string]string{"serviceUrl": "http://unused:8761/eureka"},
		"routing":     map[string]any{"prefixes": map[string]string{"/forms": "expo-form-server", "/auth": "expo-auth-server", "/forms/special": "special", "/empty": ""}},
		"publicPaths": json.RawMessage(publicPaths),
		"rateLimit":   map[string]int{"ttlSeconds": 60, "limit": 1_000_000}, // 기본값 100 이면 다른 것을 보는 테스트가 막힌다
	})
	cfg, err := config.Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	if publicPaths == `["/"]` {
		cfg.Prefixes["/"] = "root"
	}
	return cfg
}

func instances(list ...eureka.Instance) upstream.LookupFunc {
	return func(context.Context, string) ([]eureka.Instance, error) { return list, nil }
}

// send 는 원문을 그대로 보낸다. http.Client 는 헤더와 URL 을 고쳐 쓴다.
func send(t *testing.T, addr, raw string) (*http.Response, string) {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = io.WriteString(conn, raw)
	method, _, _ := strings.Cut(raw, " ")
	res, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: method})
	if err != nil {
		return nil, err.Error()
	}
	body, _ := io.ReadAll(res.Body)
	return res, string(body)
}

// req 는 HTTP/1.1 요청 원문을 만든다. 본문은 뒤에 이어 붙인다.
func req(method, target string, headers ...string) string {
	lines := append([]string{method + " " + target + " HTTP/1.1", "Host: gw.example", "Connection: close"}, headers...)
	return strings.Join(lines, "\r\n") + "\r\n\r\n"
}

func wait(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("5초 안에 일어나야 할 일이 없었다")
	}
}

func bearer(claims map[string]any) string { return "Authorization: Bearer " + token(claims) }

func wantResponse(t *testing.T, name string, res *http.Response, body string, status int, want string) {
	t.Helper()
	if res == nil || res.StatusCode != status || body != want {
		t.Errorf("%s: %v %q, want %d %q", name, res, body, status, want)
		return
	}
	if got := res.Header.Get("Content-Type"); want != "" && got != "application/json; charset=utf-8" {
		t.Errorf("%s: Content-Type %q", name, got)
	}
}

const (
	notFound     = `{"message":"Not Found"}`
	unauthorized = `{"message":"Unauthorized","statusCode":401}`
	badGateway   = `{"message":"Bad Gateway"}`
	unavailable  = `{"message":"Service Unavailable"}`
)

// ---- proxy.e2e-spec.ts ----

func TestProxyForwardsRequests(t *testing.T) {
	up := newStub(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Up", "1")
		w.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(w, "from stub")
	})
	addr := start(t, `["/forms","/auth"]`, instances(up.instance()))
	for raw, want := range map[string]seen{
		req("GET", "/forms/123"):  {target: "GET /forms/123"},
		req("GET", "/auth/login"): {target: "GET /auth/login"},
		req("DELETE", "/forms"):   {target: "DELETE /forms"},
		req("POST", "/auth/login", "Content-Length: 11") + `{"a":"b.c"}`:                 {target: "POST /auth/login", body: `{"a":"b.c"}`},
		req("DELETE", "/forms/1", "Transfer-Encoding: chunked") + "2\r\nhi\r\n0\r\n\r\n": {target: "DELETE /forms/1", body: "hi"},
		req("POST", "/forms/1", "Expect: 100-continue", "Content-Length: 0"):             {target: "POST /forms/1"},
	} {
		res, body := send(t, addr, raw)
		if res == nil || res.StatusCode != http.StatusTeapot || body != "from stub" || res.Header.Get("X-Up") != "1" {
			t.Errorf("%q: %v %q", raw, res, body)
		}
		got := up.take()
		if len(got) != 1 || got[0].target != want.target || got[0].body != want.body {
			t.Errorf("%q: 서비스가 받은 요청 %+v", raw, got)
		}
	}
}

func TestProxyReusesConnections(t *testing.T) {
	up := newStub(t, nil)
	addr := start(t, `["/forms"]`, instances(up.instance()))
	for range 15 {
		send(t, addr, req("GET", "/forms/1"))
	}
	if n := up.conns.Load(); n != 1 {
		t.Errorf("연결 %d개를 열었다, want 1개", n)
	}
}

func TestRouting(t *testing.T) {
	up := newStub(t, nil)
	var apps []string
	addr := start(t, `["/forms","/auth","/empty","/unknown"]`, func(_ context.Context, app string) ([]eureka.Instance, error) {
		apps = append(apps, app)
		return []eureka.Instance{up.instance()}, nil
	})
	for _, target := range []string{"/forms/1", "/forms/special/1", "/forms/specials", "/auth"} {
		send(t, addr, req("GET", target))
	}
	if want := []string{"expo-form-server", "special", "expo-auth-server"}; !reflect.DeepEqual(apps, want) {
		t.Errorf("조회한 앱 %v, want %v", apps, want)
	}
	up.take()
	for _, target := range []string{"/unknown/thing", "/empty/x"} {
		res, body := send(t, addr, req("GET", target))
		wantResponse(t, target, res, body, 404, notFound)
	}
	if got := up.take(); len(got) != 0 {
		t.Errorf("라우트가 없는 요청이 전달됐다: %+v", got)
	}
}

func TestUpstreamReceivesRawTarget(t *testing.T) {
	up := newStub(t, nil)
	addr := start(t, `["/"]`, instances(up.instance()))
	for target, want := range map[string]string{
		"/forms/1?a=1&b=%zz&c;d=%20+x?y": "", "/forms/1?": "", "/forms//a///b?x=//y": "", "/forms/a%2Fb%2f/%c3%a9": "", `/forms/a|b"<>^{}'`: "",
		"/forms/a;b=c+d": "", "//host/a?b": "", "/forms/%00": "", "/": "",
		"http://evil.example/forms/a?x=1": "/forms/a?x=1", "/forms/a#b": "/forms/a",
	} {
		if want == "" {
			want = target
		}
		send(t, addr, req("GET", target))
		if got := up.take(); len(got) != 1 || got[0].target != "GET "+want {
			t.Errorf("%s: 서비스가 받은 요청 %+v, want %s", target, got, want)
		}
	}
}

// ---- auth.e2e-spec.ts ----

func TestAuthentication(t *testing.T) {
	up := newStub(t, nil)
	addr := start(t, `["/auth"]`, instances(up.instance()))
	unix := time.Now().Unix()
	for name, tc := range map[string]struct {
		header string
		ok     bool
	}{
		"토큰 없음": {"X-A: 1", false}, "Basic": {"Authorization: Basic abc", false}, "소문자 bearer": {strings.Replace(bearer(nil), "Bearer", "bearer", 1), false},
		"유효": {bearer(nil), true}, "만료": {bearer(map[string]any{"iat": unix - 900, "exp": unix}), false}, "미래의 iat": {bearer(map[string]any{"iat": unix + 60, "exp": unix + 900}), false},
		"15분 초과": {bearer(map[string]any{"iat": unix - 60, "exp": unix + 841}), false}, "정확히 15분": {bearer(map[string]any{"iat": unix - 60, "exp": unix + 840}), true},
		"iat 없음": {bearer(map[string]any{"iat": nil}), false}, "exp 없음": {bearer(map[string]any{"exp": nil}), false}, "sub 없음": {bearer(map[string]any{"sub": nil}), false},
		"CRLF sub": {bearer(map[string]any{"sub": "user\r\nX-User-Role: ADMIN"}), false}, "바뀐 토큰": {bearer(nil) + "A", false},
		"scheme 없는 유효한 토큰": {"Authorization: " + token(nil), false}, "Basic 과 유효한 토큰": {"Authorization: Basic " + token(nil), false},
		"공백이 두 개": {"Authorization: Bearer  " + token(nil), false}, "Bearer 만": {"Authorization: Bearer", false},
	} {
		res, body := send(t, addr, req("GET", "/forms", tc.header))
		got := up.take()
		if tc.ok {
			if res == nil || res.StatusCode != 200 || len(got) != 1 {
				t.Errorf("%s: %v %q", name, res, body)
			}
			continue
		}
		wantResponse(t, name, res, body, 401, unauthorized)
		if len(got) != 0 {
			t.Errorf("%s: 거부한 요청이 전달됐다", name)
		}
	}
	// 인증이 라우팅과 차단보다 먼저다. 토큰 없는 요청에 경로가 있는지 알려 주지 않는다.
	for _, target := range []string{"/unknown", "/forms/internal"} {
		res, body := send(t, addr, req("GET", target))
		wantResponse(t, target, res, body, 401, unauthorized)
	}
}

func TestIdentityHeaders(t *testing.T) {
	up := newStub(t, nil)
	addr := start(t, `["/auth"]`, instances(up.instance()))
	admin := bearer(map[string]any{"role": "ROLE_ADMIN"})
	forged := []string{"X-User-Id: evil", "x-user-id: evil2", "X-USER-ROLE: ROLE_ROOT", "X-Internal-Token: t", "X-Bff-Token: b", "Tracestate: a=b", "Traceparent: 00-1-2-01"}
	for name, tc := range map[string]struct {
		target, auth string
		headers      []string
		id, role     []string
	}{
		"검증된 값":            {"/forms", admin, nil, []string{"user-1"}, []string{"ROLE_ADMIN"}},
		"숫자 sub":           {"/forms", bearer(map[string]any{"sub": 7}), nil, []string{"7"}, nil},
		"위조한 값을 바꾼다":       {"/forms", admin, forged, []string{"user-1"}, []string{"ROLE_ADMIN"}},
		"role 없는 토큰":       {"/forms", bearer(nil), forged, []string{"user-1"}, nil},
		"공개 경로":            {"/auth/login", "X-A: 1", forged, nil, nil},
		"토큰이 있는 공개 경로":     {"/auth/login", admin, forged, nil, nil},
		"Connection 으로 제거": {"/forms", admin, append([]string{"Connection: X-User-Id, X-User-Role, Authorization, X-Forwarded-For", "X-Forwarded-For: 1.1.1.1"}, forged...), []string{"user-1"}, []string{"ROLE_ADMIN"}},
	} {
		send(t, addr, req("GET", tc.target, append([]string{tc.auth}, tc.headers...)...))
		got := up.take()
		if len(got) != 1 {
			t.Errorf("%s: 전달 %d건", name, len(got))
			continue
		}
		h := got[0].header
		if !reflect.DeepEqual(h.Values("X-User-Id"), tc.id) || !reflect.DeepEqual(h.Values("X-User-Role"), tc.role) {
			t.Errorf("%s: X-User-Id %q, X-User-Role %q", name, h.Values("X-User-Id"), h.Values("X-User-Role"))
		}
		for _, dropped := range []string{"X-Internal-Token", "X-Bff-Token", "Tracestate"} {
			if h.Get(dropped) != "" {
				t.Errorf("%s: %s 가 전달됐다", name, dropped)
			}
		}
		if got := h.Values("Traceparent"); len(got) != 1 || !traceparent.MatchString(got[0]) {
			t.Errorf("%s: Traceparent %q", name, got)
		}
		if want, ok := strings.CutPrefix(tc.auth, "Authorization: "); ok && h.Get("Authorization") != want {
			t.Errorf("%s: Authorization 이 바뀌었다", name)
		}
		if name == "Connection 으로 제거" && h.Get("X-Forwarded-For") != "1.1.1.1" {
			t.Errorf("X-Forwarded-For 가 지워졌다")
		}
	}

	// 요청 트레일러로도 신원 헤더를 보낼 수 없다.
	send(t, addr, req("POST", "/auth", "Transfer-Encoding: chunked", "Trailer: X-User-Id")+"2\r\nhi\r\n0\r\nX-User-Id: evil\r\n\r\n")
	if got := up.take(); len(got) != 1 || got[0].body != "hi" || len(got[0].trailer) != 0 {
		t.Errorf("트레일러: %+v", got)
	}
}

// ---- public-path-method.e2e-spec.ts ----

func TestMethodAwarePublicPaths(t *testing.T) {
	up := newStub(t, nil)
	addr := start(t, `["POST /auth","POST /auth/signin","PATCH /auth"]`, instances(up.instance()))
	for request, want := range map[string]int{
		"POST /auth": 200, "POST /auth/signin": 200, "PATCH /auth": 200, "DELETE /auth": 401, "GET /auth": 401, "POST /auth/withdraw": 401,
	} {
		method, target, _ := strings.Cut(request, " ")
		if res, body := send(t, addr, req(method, target, "Content-Length: 0")); res == nil || res.StatusCode != want {
			t.Errorf("%s: %v %q, want %d", request, res, body, want)
		}
	}
	up.take()
	send(t, addr, req("DELETE", "/auth", bearer(map[string]any{"sub": "7"})))
	if got := up.take(); len(got) != 1 || got[0].header.Get("X-User-Id") != "7" {
		t.Errorf("로그아웃 요청에 신원이 없다: %+v", got)
	}
}

// ---- no-healthy-instance.e2e-spec.ts, 연결 실패 ----

func TestUpstreamFailures(t *testing.T) {
	closed := httptest.NewServer(nil)
	refused := (&stub{Server: closed}).instance()
	closed.Close()
	reset := newStub(t, func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	down := refused
	down.Status = "DOWN"
	for name, tc := range map[string]struct {
		lookup upstream.LookupFunc
		status int
		body   string
	}{
		"인스턴스 0개":   {instances(), 503, unavailable},
		"모두 DOWN":   {instances(down), 503, unavailable},
		"Eureka 실패": {func(context.Context, string) ([]eureka.Instance, error) { return nil, errors.New("secret-eureka-host") }, 502, badGateway},
		"연결 거부":     {instances(refused), 502, badGateway},
		"응답 전에 끊김":  {instances(reset.instance()), 502, badGateway},
	} {
		addr := start(t, `["/forms"]`, tc.lookup)
		for _, raw := range []string{req("GET", "/forms"), req("POST", "/forms", "Content-Length: 2") + "hi"} {
			res, body := send(t, addr, raw)
			wantResponse(t, name, res, body, tc.status, tc.body)
		}
	}
	if got := reset.take(); len(got) != 2 {
		t.Errorf("응답 전에 끊긴 요청을 다시 보냈다: %d건", len(got))
	}
}

// ---- 게이트웨이가 직접 답하는 경로 ----

func TestHealth(t *testing.T) {
	addr := start(t, `["/health"]`, instances())
	for request, want := range map[string]struct {
		status int
		body   string
	}{
		"GET /health":     {200, `{"status":"ok"}`},
		"GET /health/":    {200, `{"status":"ok"}`},
		"GET /health?x=1": {200, `{"status":"ok"}`},
		"HEAD /health":    {200, ""},
		"POST /health":    {404, `{"message":"Cannot POST /health","error":"Not Found","statusCode":404}`},
		"GET /health/x?<": {404, `{"message":"Cannot GET /health/x?<","error":"Not Found","statusCode":404}`},
		"GET /HEALTH":     {401, unauthorized},
		"GET /healthy":    {401, unauthorized},
		"OPTIONS *":       {404, `{"message":"Cannot OPTIONS *","error":"Not Found","statusCode":404}`},
		"GET *":           {404, `{"message":"Cannot GET *","error":"Not Found","statusCode":404}`},
	} {
		method, target, _ := strings.Cut(request, " ")
		res, body := send(t, addr, req(method, target))
		wantResponse(t, request, res, body, want.status, want.body)
	}
	// Express 라우팅은 대소문자를 구별하지 않고, 공개 경로는 구별한다.
	res, body := send(t, addr, req("GET", "/HEALTH", bearer(nil)))
	wantResponse(t, "토큰이 있는 /HEALTH", res, body, 200, `{"status":"ok"}`)

	// 하위 경로와 다른 메서드는 소문자 /health 만 게이트웨이가 답한다.
	for _, request := range []string{"GET /HEALTH/x", "POST /Health"} {
		method, target, _ := strings.Cut(request, " ")
		res, body = send(t, addr, req(method, target, bearer(nil)))
		wantResponse(t, request, res, body, 404, notFound)
	}

	// publicPaths 에 없으면 /health 도 토큰이 필요하다.
	res, body = send(t, start(t, `[]`, instances()), req("GET", "/health"))
	wantResponse(t, "공개가 아닌 /health", res, body, 401, unauthorized)
}

func TestBlockedAndMalformedPathsAreNeverForwarded(t *testing.T) {
	up := newStub(t, nil)
	addr := start(t, `["/"]`, instances(up.instance()))
	for _, target := range []string{
		"/forms/internal", "/forms/%69nternal/x", "/forms/%2569nternal", "/forms/internal;a=1", "/forms/../auth", "/forms/%2e%2e/auth", "/forms/a%2F..%2Fb", `/forms/a\internal`,
		"/forms/%25zz", "http://evil.example/forms/../internal",
	} {
		res, body := send(t, addr, req("GET", target))
		wantResponse(t, target, res, body, 404, notFound)
	}
	for target, segment := range map[string]string{"/forms/%ff": "%ff", "/health/%c0%ae": "%c0%ae"} {
		res, body := send(t, addr, req("GET", target))
		wantResponse(t, target, res, body, 400, `{"message":"Failed to decode param '`+segment+`'","error":"Bad Request","statusCode":400}`)
	}
	// 아래는 net/http 나 입구가 본문 계약 없이 끊는다. 상태 코드만 NestJS 와 같다.
	for _, target := range []string{"/forms/%zz", "/forms/%", "/forms/\xc3\xa9", "/forms/a\tb"} {
		if res, body := send(t, addr, req("GET", target)); res == nil || res.StatusCode != 400 {
			t.Errorf("%q: %v %q, want 400", target, res, body)
		}
	}
	if res, _ := send(t, addr, req("CONNECT", "forms.example:443")); res != nil {
		t.Errorf("CONNECT 는 응답 없이 끊어야 한다: %v", res)
	}
	if got := up.take(); len(got) != 0 {
		t.Errorf("막아야 할 요청이 전달됐다: %+v", got)
	}
}

// ---- httputil.ReverseProxy 와 http-proxy 의 차이 ----

func TestForwardedHeaders(t *testing.T) {
	up := newStub(t, nil)
	addr := start(t, `["/forms"]`, instances(up.instance()))
	send(t, addr, req("GET", "/forms"))
	got := up.take()
	delete(got[0].header, "Traceparent")
	if len(got) != 1 || len(got[0].header) != 0 || got[0].host != up.Listener.Addr().String() {
		t.Errorf("클라이언트가 보내지 않은 헤더가 붙었거나 Host 가 다르다: %+v", got)
	}

	send(t, addr, req("GET", "/forms",
		"X-Forwarded-For: 1.1.1.1", "X-Forwarded-For: 2.2.2.2", "X-Forwarded-Host: h", "X-Forwarded-Proto: https", "Forwarded: for=1", "Via: 1.1 a",
		"User-Agent: u1", "User-Agent: u2", "Content-Type: a/b", "Content-Type: c/d", "Accept-Encoding: br", "Cookie: a=1", "Cookie: b=2",
		"Authorization: Bearer one", "Authorization: Bearer two",
		"Upgrade: websocket", "Connection: Upgrade", "Keep-Alive: 5", "Proxy-Authorization: x"))
	want := http.Header{
		"X-Forwarded-For": {"1.1.1.1", "2.2.2.2"}, "X-Forwarded-Host": {"h"}, "X-Forwarded-Proto": {"https"}, "Forwarded": {"for=1"}, "Via": {"1.1 a"},
		"User-Agent": {"u1"}, "Content-Type": {"a/b"}, "Accept-Encoding": {"br"}, "Cookie": {"a=1", "b=2"}, "Authorization": {"Bearer one"},
	}
	got = up.take()
	delete(got[0].header, "Traceparent")
	if len(got) != 1 || !reflect.DeepEqual(got[0].header, want) {
		t.Errorf("서비스가 받은 헤더 %+v\nwant %v", got, want)
	}
}

func TestResponseIsPassedThrough(t *testing.T) {
	const gzipped = "\x1f\x8b not really gzip"
	up := newStub(t, func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h["Set-Cookie"] = []string{"a=1", "b=2"}
		h.Set("Content-Encoding", "gzip")
		h.Set("Date", "Mon, 01 Jan 2024 00:00:00 GMT")
		h.Set("Location", "http://elsewhere.example/x")
		w.WriteHeader(http.StatusFound)
		_, _ = io.WriteString(w, gzipped)
	})
	res, body := send(t, start(t, `["/forms"]`, instances(up.instance())), req("GET", "/forms"))
	if res == nil || res.StatusCode != 302 || body != gzipped {
		t.Fatalf("%v %q", res, body)
	}
	h := res.Header
	if len(h["Set-Cookie"]) != 2 || h.Get("Content-Encoding") != "gzip" || h.Get("Location") != "http://elsewhere.example/x" ||
		!reflect.DeepEqual(h["Date"], []string{"Mon, 01 Jan 2024 00:00:00 GMT"}) || h.Get("Via") != "" {
		t.Errorf("응답 헤더 %v", h)
	}
}

// net/http 는 Content-Type 이 없으면 본문을 보고 추측해 붙인다. 서비스가 보내지 않은 헤더는 붙이지 않는다.
func TestMissingContentTypeIsNotGuessed(t *testing.T) {
	up := newStub(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header()["Content-Type"] = nil
		_, _ = io.WriteString(w, "<html>")
	})
	res, body := send(t, start(t, `["/forms"]`, instances(up.instance())), req("GET", "/forms"))
	if res == nil || body != "<html>" || res.Header.Values("Content-Type") != nil {
		t.Errorf("%v %q", res, body)
	}
}

// 서비스가 보낸 조각은 바로 클라이언트에 닿아야 한다. Content-Length 가 있어도 같다.
func TestResponseStreams(t *testing.T) {
	for name, headers := range map[string]map[string]string{"SSE": {"Content-Type": "text/event-stream"}, "Content-Length": {"Content-Length": "10"}} {
		release := make(chan struct{})
		up := newStub(t, func(w http.ResponseWriter, r *http.Request) {
			for k, v := range headers {
				w.Header().Set(k, v)
			}
			_, _ = io.WriteString(w, "12345")
			_ = http.NewResponseController(w).Flush()
			select {
			case <-release:
				_, _ = io.WriteString(w, "67890")
			case <-r.Context().Done():
			}
		})
		client := http.Client{Timeout: 5 * time.Second}
		res, err := client.Get("http://" + start(t, `["/forms"]`, instances(up.instance())) + "/forms")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		first := make([]byte, 5)
		if _, err := io.ReadFull(res.Body, first); err != nil || string(first) != "12345" {
			t.Errorf("%s: 첫 조각 %q, %v", name, first, err)
		}
		close(release)
		if rest, err := io.ReadAll(res.Body); err != nil || string(rest) != "67890" {
			t.Errorf("%s: 나머지 %q, %v", name, rest, err)
		}
		res.Body.Close()
	}
}

func TestTruncatedResponseClosesClientConnection(t *testing.T) {
	up := newStub(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "12345")
		_ = http.NewResponseController(w).Flush()
		panic(http.ErrAbortHandler)
	})
	res, err := http.Get("http://" + start(t, `["/forms"]`, instances(up.instance())) + "/forms")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if body, err := io.ReadAll(res.Body); err == nil {
		t.Errorf("잘린 응답이 정상 종료로 보인다: %q", body)
	}
}

func TestClientDisconnectCancelsUpstream(t *testing.T) {
	started, cancelled := make(chan struct{}), make(chan struct{})
	up := newStub(t, func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(cancelled)
	})
	conn, err := net.Dial("tcp", start(t, `["/forms"]`, instances(up.instance())))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(conn, req("GET", "/forms"))
	wait(t, started)
	conn.Close()
	wait(t, cancelled)
}

func TestClientLeavingDuringLookupSendsNothing(t *testing.T) {
	for name, raw := range map[string]string{
		"GET":  req("GET", "/forms/left"),
		"POST": req("POST", "/forms/left", "Content-Length: 2") + "{}",
	} {
		up := newStub(t, nil)
		started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
		addr := start(t, `["/forms"]`, func(context.Context, string) ([]eureka.Instance, error) {
			close(started)
			<-release
			defer close(done)
			return []eureka.Instance{up.instance()}, nil
		})
		conn, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(conn, raw)
		wait(t, started)
		conn.Close()
		time.Sleep(200 * time.Millisecond) // 서버가 연결 종료를 알아챌 시간
		close(release)
		wait(t, done)
		send(t, addr, req("GET", "/forms/next"))
		if got := up.take(); len(got) != 1 || got[0].target != "GET /forms/next" {
			t.Errorf("%s: 떠난 클라이언트의 요청이 전달됐다: %+v", name, got)
		}
	}
}

func TestUpstreamConnectionCap(t *testing.T) {
	const extra = 8
	var active atomic.Int32
	release := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		active.Add(1)
		<-release
	}))
	defer up.Close()
	client := http.Client{Transport: newTransport()}
	var wg sync.WaitGroup
	for range upstreamMaxConns + extra {
		wg.Go(func() {
			res, err := client.Get(up.URL)
			if err != nil {
				t.Error(err)
				return
			}
			res.Body.Close()
		})
	}
	for deadline := time.Now().Add(10 * time.Second); active.Load() < upstreamMaxConns && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if n := active.Load(); n != upstreamMaxConns {
		t.Errorf("동시 연결 %d개, want %d개", n, upstreamMaxConns)
	}
	close(release)
	wg.Wait() // 줄을 선 요청도 결국 처리된다
}

// ---- 요청 본문을 다 받기 전에 답하는 경우. 아래 요청은 Connection: close 를 보내지 않는다 ----

func dial(t *testing.T, addr string) (net.Conn, *bufio.Reader) {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	return conn, bufio.NewReader(conn)
}

func TestRejectionDoesNotWaitForBody(t *testing.T) {
	addr := start(t, `["/health"]`, instances())
	conn, reader := dial(t, addr)
	_, _ = io.WriteString(conn, "POST /forms HTTP/1.1\r\nHost: a\r\nContent-Length: 10\r\n\r\n12345")
	if res, err := http.ReadResponse(reader, nil); err != nil || res.StatusCode != 401 {
		t.Fatalf("본문을 기다리느라 401 을 보내지 않는다: %v, %v", res, err)
	}

	// 본문이 끝까지 온 요청은 거부한 뒤에도 연결을 다시 쓴다.
	conn, reader = dial(t, addr)
	_, _ = io.WriteString(conn, "POST /forms HTTP/1.1\r\nHost: a\r\nContent-Length: 2\r\n\r\nhiGET /health HTTP/1.1\r\nHost: a\r\n\r\n")
	for _, want := range []int{401, 200} {
		res, err := http.ReadResponse(reader, nil)
		if err != nil || res.StatusCode != want {
			t.Fatalf("%v, %v, want %d", res, err, want)
		}
		_, _ = io.Copy(io.Discard, res.Body)
	}
}

func TestUpstreamAnswersBeforeReadingBody(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(w).EnableFullDuplex()
		_, _ = io.WriteString(w, "abc")
		_ = http.NewResponseController(w).Flush()
		n, _ := io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, strconv.FormatInt(n, 10))
	}))
	defer up.Close()
	conn, reader := dial(t, start(t, `["/forms"]`, instances((&stub{Server: up}).instance())))
	half := strings.Repeat("x", 50000)
	_, _ = io.WriteString(conn, "POST /forms HTTP/1.1\r\nHost: a\r\nContent-Length: 100000\r\n\r\n"+half)
	res, err := http.ReadResponse(reader, nil)
	if err != nil {
		t.Fatalf("서비스가 먼저 보낸 응답이 오지 않는다: %v", err)
	}
	_, _ = io.WriteString(conn, half)
	if body, err := io.ReadAll(res.Body); err != nil || string(body) != "abc100000" {
		t.Errorf("%q, %v", body, err)
	}
}

// 클라이언트가 502 를 만들 수 있으면 502 경보를 믿을 수 없다.
func TestBrokenRequestBodyIsNotAnUpstreamFailure(t *testing.T) {
	var log syncBuffer
	up := newStub(t, nil)
	addr := startWithLog(t, `["/forms"]`, instances(up.instance()), slog.New(slog.NewTextHandler(&log, nil)))
	conn, reader := dial(t, addr)
	_, _ = io.WriteString(conn, "POST /forms HTTP/1.1\r\nHost: a\r\nTransfer-Encoding: chunked\r\n\r\n2\r\nhi\r\nzz\r\n")
	res, err := http.ReadResponse(reader, nil)
	if err != nil || res.StatusCode != 400 || !res.Close {
		t.Errorf("깨진 chunk: %v, %v, want 400 과 연결 종료", res, err)
	}
	conn, reader = dial(t, addr)
	_, _ = io.WriteString(conn, "POST /forms HTTP/1.1\r\nHost: a\r\nContent-Length: 10\r\n\r\n123")
	_ = conn.(*net.TCPConn).CloseWrite()
	if res, err := http.ReadResponse(reader, nil); err != nil || res.StatusCode != 400 {
		t.Errorf("모자란 본문: %v, %v, want 400", res, err)
	}
	if strings.Contains(log.String(), "ERROR") {
		t.Errorf("클라이언트 잘못을 서비스 장애로 남겼다: %s", log.String())
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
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

// Content-Length 와 Transfer-Encoding 을 함께 보내면 앞의 프록시와 요청의 끝을 다르게 볼 수 있다. 뒤에 이어진 바이트를 새 요청으로 읽지 않는다.
func TestConnectionClosesAfterTransferEncoding(t *testing.T) {
	early := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusEarlyHints) }
	for name, handle := range map[string]http.HandlerFunc{"보통": nil, "103 뒤": early} {
		up := newStub(t, handle)
		conn, reader := dial(t, start(t, `["/forms"]`, instances(up.instance())))
		_, _ = io.WriteString(conn, "POST /forms/1 HTTP/1.1\r\nHost: a\r\nContent-Length: 5\r\nTransfer-Encoding: chunked\r\n\r\n0\r\n\r\nGET /forms/2 HTTP/1.1\r\nHost: a\r\n\r\n")
		res, err := http.ReadResponse(reader, nil)
		if err != nil || res.StatusCode != 200 || !res.Close {
			t.Fatalf("%s: %v, %v", name, res, err)
		}
		if rest, err := io.ReadAll(reader); err != nil || len(rest) != 0 {
			t.Errorf("%s: 연결이 닫히지 않았다: %q, %v", name, rest, err)
		}
		if got := up.take(); len(got) != 1 {
			t.Errorf("%s: 전달 %d건, want 1건", name, len(got))
		}
	}
}

func TestInterimResponseIsDropped(t *testing.T) {
	up := newStub(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Link", "</a>")
		w.WriteHeader(http.StatusEarlyHints)
		w.Header().Del("Link")
		w.Header()["Content-Type"] = nil
		_, _ = io.WriteString(w, "<html>")
	})
	res, body := send(t, start(t, `["/forms"]`, instances(up.instance())), req("GET", "/forms"))
	if res == nil || res.StatusCode != 200 || body != "<html>" || res.Header.Values("Content-Type") != nil || res.Header.Get("Link") != "" {
		t.Errorf("%v %q", res, body)
	}
}
