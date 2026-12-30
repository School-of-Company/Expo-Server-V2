package gateway

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"gateway-go/internal/config"
	"gateway-go/internal/metrics"
	"gateway-go/internal/netrange"
	"gateway-go/internal/upstream"
)

const tooMany = `{"statusCode":429,"message":"ThrottlerException: Too Many Requests"}`

// startConfigured 는 설정을 바꿔 게이트웨이를 띄운다.
func startConfigured(t *testing.T, publicPaths string, lookup upstream.LookupFunc, change func(*config.Config)) string {
	t.Helper()
	cfg := gatewayConfig(t, publicPaths)
	change(cfg)
	handler, err := New(cfg, lookup, slog.New(slog.DiscardHandler), Telemetry{Metrics: metrics.New()})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(nil)
	server.Config = NewServer(handler, slog.New(slog.DiscardHandler))
	server.Start()
	t.Cleanup(server.Close)
	return server.Listener.Addr().String()
}

// from 은 앞의 프록시가 붙인 클라이언트 주소다. 테스트는 127.0.0.1 에서 연결하므로 게이트웨이가 이 값을 믿는다.
func from(ips string) string { return "X-Forwarded-For: " + ips }

// wantStatuses 는 요청을 차례로 보내고 상태 코드를 비교한다. 마지막 응답을 돌려준다.
func wantStatuses(t *testing.T, addr, raw string, want ...int) (res *http.Response) {
	t.Helper()
	for i, status := range want {
		var body string
		if res, body = send(t, addr, raw); res == nil || res.StatusCode != status {
			t.Fatalf("%q %d번째: %v %q, want %d", raw, i+1, res, body, status)
		}
		if status == http.StatusTooManyRequests && body != tooMany && !strings.HasPrefix(raw, "HEAD") {
			t.Errorf("%q: 429 본문 %q", raw, body)
		}
	}
	return res
}

func wantHeaders(t *testing.T, res *http.Response, want map[string]string) {
	t.Helper()
	for name, value := range want {
		if got := strings.Join(res.Header.Values(name), "|"); got != value {
			t.Errorf("%s: %q, want %q", name, got, value)
		}
	}
}

// ---- rate-limit.e2e-spec.ts ----

func TestRateLimit(t *testing.T) {
	up := newStub(t, nil)
	addr := startConfigured(t, `["/"]`, instances(up.instance()), func(cfg *config.Config) {
		cfg.RateLimit = config.RateLimit{Default: config.Limit{TTLSeconds: 60, Limit: 2}}
	})
	raw := req("GET", "/forms/1", from("203.0.113.10"))
	wantHeaders(t, wantStatuses(t, addr, raw, 200), map[string]string{"X-RateLimit-Limit": "2", "X-RateLimit-Remaining": "1", "X-RateLimit-Reset": "60", "Retry-After": ""})
	wantHeaders(t, wantStatuses(t, addr, raw, 200), map[string]string{"X-RateLimit-Remaining": "0"})
	wantHeaders(t, wantStatuses(t, addr, raw, 429), map[string]string{"Retry-After": "60", "X-RateLimit-Limit": "", "X-RateLimit-Remaining": ""})
	if got := up.take(); len(got) != 2 {
		t.Errorf("막은 요청이 전달됐다: %d건", len(got))
	}
	// 다른 경로도 같은 한도를 쓰고, 다른 IP 와 상태 확인은 따로 센다.
	wantStatuses(t, addr, req("DELETE", "/auth/x", from("203.0.113.10")), 429)
	wantStatuses(t, addr, req("GET", "/forms/1", from("203.0.113.11")), 200)
	wantStatuses(t, addr, req("GET", "/health", from("203.0.113.10")), 200, 200, 429)
	wantStatuses(t, addr, req("GET", "/ready", from("203.0.113.10")), 200, 200, 200)
}

// 막은 요청은 토큰을 검증하지 않는다. 토큰이 없는 요청도 센다.
func TestRateLimitComesBeforeAuthentication(t *testing.T) {
	addr := startConfigured(t, `[]`, instances(), func(cfg *config.Config) { cfg.RateLimit.Default.Limit = 1 })
	wantStatuses(t, addr, req("GET", "/forms"), 401, 429)
}

func TestUpstreamRateLimitHeadersWin(t *testing.T) {
	up := newStub(t, func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("X-RateLimit-Limit", "7") })
	addr := start(t, `["/"]`, instances(up.instance()))
	wantHeaders(t, wantStatuses(t, addr, req("GET", "/forms"), 200), map[string]string{"X-RateLimit-Limit": "7", "X-RateLimit-Remaining": "999999"})
}

// ---- sms-, survey-, signin-rate-limit.e2e-spec.ts, participant-browser.e2e-spec.ts 의 인증 코드 한도 ----

func TestNamedLimits(t *testing.T) {
	up := newStub(t, nil)
	addr := startConfigured(t, `["/"]`, instances(up.instance()), func(cfg *config.Config) {
		two := &config.Limit{TTLSeconds: 600, Limit: 2}
		cfg.RateLimit = config.RateLimit{Default: config.Limit{TTLSeconds: 60, Limit: 100}, SMS: two, Survey: two, ParticipantAuthCode: two, Signin: two}
		cfg.Docs = &config.Docs{Services: []config.DocsService{{Name: "알림", URL: "/sms/v3/api-docs"}}}
	})
	for i, tc := range []struct {
		name            string
		spend, limited  []string // 한도를 쓰는 요청, 다 쓴 뒤 막히는 요청
		free, exhausted []string // 한도와 상관없는 요청, 응답의 헤더
	}{
		{"Sms", []string{"POST /sms", "GET /sms?phoneNumber=01000000000"}, []string{"POST /sms/verify/", "GET /sms/v3/api-docs/", "HEAD /sms/v3/api-docs", "POST /sms/v3/api-docs"}, []string{"GET /sms/v3/api-docs", "GET /sms/v3/api-docs?group=x", "POST /sms-other", "POST /auth"}, nil},
		{"Survey", []string{"POST /surveys/answer/public/1", "POST /surveys/answer/public"}, []string{"POST /surveys/answer/public/2"}, []string{"GET /surveys/answer/public/1", "POST /surveys/answer/publicity"}, nil},
		{"Participantauthcode", []string{"POST /participant-auth/code", "POST /participant-auth/%63ode"}, []string{"POST /participant-auth/code;x", "POST /participant-auth/code//"}, []string{"GET /participant-auth/code", "POST /participant-auth/code/x"}, nil},
		{"Signin", []string{"POST /auth/signin", "POST /auth/%73ignin"}, []string{"POST /auth/signin;x=1", "POST /auth/signin/", "POST /auth/signin%3Bx"}, []string{"GET /auth/signin", "POST /auth", "POST /auth/signin/x"}, nil},
	} {
		ip := "203.0.113." + strconv.Itoa(i)
		ask := func(line string, status int) *http.Response {
			method, target, _ := strings.Cut(line, " ")
			return wantStatuses(t, addr, req(method, target, from(ip), "Content-Length: 0"), status)
		}
		for _, line := range tc.free {
			if res := ask(line, 200); res.Header.Get("X-RateLimit-Limit-"+tc.name) != "" {
				t.Errorf("%s: 세지 않을 요청을 셌다", line)
			}
		}
		for n, line := range tc.spend {
			wantHeaders(t, ask(line, 200), map[string]string{"X-RateLimit-Limit-" + tc.name: "2", "X-RateLimit-Remaining-" + tc.name: strconv.Itoa(1 - n), "X-RateLimit-Reset-" + tc.name: "600", "X-RateLimit-Limit": "100"})
		}
		for _, line := range tc.limited {
			wantHeaders(t, ask(line, 429), map[string]string{"Retry-After-" + tc.name: "600", "Retry-After": "", "X-RateLimit-Limit": "100"})
		}
		for _, line := range tc.free {
			ask(line, 200)
		}
	}
}

func TestDefaultLimitStillAppliesToNamedPaths(t *testing.T) {
	up := newStub(t, nil)
	addr := startConfigured(t, `["/"]`, instances(up.instance()), func(cfg *config.Config) {
		cfg.RateLimit = config.RateLimit{Default: config.Limit{TTLSeconds: 60, Limit: 3}, Signin: &config.Limit{TTLSeconds: 60, Limit: 10}}
	})
	wantStatuses(t, addr, req("POST", "/auth", "Content-Length: 0"), 200, 200)
	wantHeaders(t, wantStatuses(t, addr, req("POST", "/auth/signin", "Content-Length: 0"), 200, 429), map[string]string{"Retry-After": "60", "Retry-After-Signin": ""})
}

// ---- trusted-proxy-, bff-client-ip-rate-limit.e2e-spec.ts ----

func TestClientIP(t *testing.T) {
	next, _ := netrange.Parse("198.51.100.7")
	token := strings.Repeat("t", 48)
	const vercel = "192.0.2.50"
	for name, tc := range map[string]struct {
		peer, forwarded, bff, want string
	}{
		"프록시 없이 온 요청":           {"203.0.113.9:1", "10.0.0.1", "", "203.0.113.9"},
		"Apache 뒤":              {"127.0.0.1:1", "203.0.113.10", "", "203.0.113.10"},
		"IPv6 루프백":              {"[::1]:1", "203.0.113.10", "", "203.0.113.10"},
		"Next 뒤":                {"127.0.0.1:1", "203.0.113.10, 198.51.100.7", "", "203.0.113.10"},
		"IPv4-mapped 로 적힌 Next": {"127.0.0.1:1", "203.0.113.10,::ffff:198.51.100.7", "", "203.0.113.10"},
		"위조한 값":                 {"127.0.0.1:1", "10.0.0.1, 198.51.100.66", "", "198.51.100.66"},
		"믿지 않는 주소에서 멈춘다":        {"127.0.0.1:1", "10.0.0.1, 192.0.2.50, 198.51.100.7", "", "192.0.2.50"},
		"모두 믿는 주소":              {"127.0.0.1:1", "198.51.100.7, 127.0.0.1", "", "198.51.100.7"},
		"헤더가 없다":                {"127.0.0.1:1", "", "", "127.0.0.1"},
		"빈 항목":                  {"127.0.0.1:1", " , 203.0.113.10 ,, ", "", "203.0.113.10"},
		"IP 가 아닌 값":             {"127.0.0.1:1", "203.0.113.10, unknown", "", "unknown"},
		"IPv6 는 /64 로 묶는다":      {"127.0.0.1:1", "2001:db8:1:2:3:4:5:6", "", "2001:db8:1:2::/64"},
		"BFF 가 알려 준 IP":         {"127.0.0.1:1", "203.0.113.10, " + vercel, token, "203.0.113.10"},
		"BFF 앞에 위조한 값":          {"127.0.0.1:1", "10.0.0.1, 203.0.113.10, " + vercel, token, "203.0.113.10"},
		"BFF 토큰이 틀렸다":           {"127.0.0.1:1", "203.0.113.10, " + vercel, token + "x", vercel},
		"BFF 토큰이 없다":            {"127.0.0.1:1", "203.0.113.10, " + vercel, "", vercel},
		"BFF 가 알려 준 IP 가 없다":    {"127.0.0.1:1", vercel, token, vercel},
		"BFF 의 IPv6":            {"127.0.0.1:1", "2001:db8::1, " + vercel, token, "2001:db8::/64"},
		"BFF 의 IPv4-mapped":     {"127.0.0.1:1", "::ffff:203.0.113.10, " + vercel, token, vercel},
		"BFF 의 zone":            {"127.0.0.1:1", "fe80::1%eth0, " + vercel, token, vercel},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = tc.peer
		if tc.forwarded != "" {
			r.Header.Set("X-Forwarded-For", tc.forwarded)
		}
		if tc.bff != "" {
			r.Header.Set("X-Bff-Token", tc.bff)
		}
		if got := clientIP(r, netrange.Set{next}, token); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	// 설정에 토큰이 없으면 헤더를 보지 않는다. 토큰을 두 번 보내도 믿지 않는다.
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:1"
	r.Header = http.Header{"X-Forwarded-For": {"203.0.113.10", vercel}, "X-Bff-Token": {""}}
	if got := clientIP(r, nil, ""); got != vercel {
		t.Errorf("토큰 설정이 없다: %q", got)
	}
	r.Header["X-Bff-Token"] = []string{token, token}
	if got := clientIP(r, nil, token); got != vercel {
		t.Errorf("토큰이 두 줄: %q", got)
	}
}

func TestLimitCountsUsersBehindBFF(t *testing.T) {
	up := newStub(t, nil)
	token := strings.Repeat("t", 48)
	addr := startConfigured(t, `["/auth"]`, instances(up.instance()), func(cfg *config.Config) {
		cfg.BFFToken, cfg.RateLimit.Default.Limit = token, 2
	})
	ask := func(user, token string) string {
		return req("GET", "/auth/me", from(user+", 192.0.2.50"), "X-Bff-Token: "+token)
	}
	wantStatuses(t, addr, ask("203.0.113.10", token), 200, 200, 429)
	wantStatuses(t, addr, ask("203.0.113.11", token), 200)
	wantStatuses(t, addr, ask("203.0.113.12", "wrong"), 200, 200)
	wantStatuses(t, addr, ask("203.0.113.13", "wrong"), 429)
	for _, got := range up.take() {
		if got.header.Get("X-Bff-Token") != "" {
			t.Error("X-Bff-Token 이 서비스로 전달됐다")
		}
	}
}

// ---- @nestjs/throttler 의 계산 ----

func TestLimiterWindowAndBlock(t *testing.T) {
	l := newLimiter("", config.Limit{TTLSeconds: 10, Limit: 2}, nil)
	key := budget{"api", "a"}
	for _, step := range []struct {
		at                       float64
		remaining, reset, blocks int // blocks 는 Retry-After 의 초. 0 이면 통과
	}{
		{0, 1, 10, 0}, {4, 0, 6, 0},
		{10.5, 0, 10, 0},                               // 0초의 요청이 빠져 하나를 더 받는다. 4초의 요청은 남아 있다
		{11, 0, 0, 10}, {15, 0, 0, 6}, {20.5, 0, 0, 1}, // 11초부터 10초 동안 막는다
		{21, 1, 10, 0}, {22, 0, 9, 0}, {22, 0, 0, 10}, // 차단이 끝나면 처음부터 다시 센다
	} {
		at := l.epoch.Add(time.Duration(step.at * float64(time.Second)))
		remaining, reset, retryAfter := l.hit(key, at)
		if retry := seconds(retryAfter); retry != strconv.Itoa(step.blocks) || (step.blocks == 0 && (remaining != step.remaining || seconds(reset) != strconv.Itoa(step.reset))) {
			t.Errorf("%v초: remaining %d, reset %s, retry %s, want %+v", step.at, remaining, seconds(reset), retry, step)
		}
	}
}

// 기간이 지난 IP 의 기록은 지운다. 아직 막고 있는 IP 는 남긴다.
func TestLimiterForgetsIdleClients(t *testing.T) {
	l := newLimiter("", config.Limit{TTLSeconds: 90, Limit: 1}, nil)
	at := func(seconds int) time.Time { return l.epoch.Add(time.Duration(seconds) * time.Second) }
	for i := range 1000 {
		l.hit(budget{"api", strconv.Itoa(i)}, at(0))
	}
	l.hit(budget{"api", "blocked"}, at(30))
	l.hit(budget{"api", "blocked"}, at(80))
	l.hit(budget{"api", "new"}, at(145))
	if len(l.records) != 2 {
		t.Errorf("기록 %d개, want 2개", len(l.records))
	}
	if _, _, retryAfter := l.hit(budget{"api", "blocked"}, at(146)); retryAfter != 24*time.Second {
		t.Errorf("막힌 IP 를 잊었다: %v", retryAfter)
	}
}

func TestLimitsRunInTTLOrder(t *testing.T) {
	limiters := newLimiters(config.RateLimit{Default: config.Limit{TTLSeconds: 60, Limit: 1}, SMS: &config.Limit{TTLSeconds: 60, Limit: 1}, Survey: &config.Limit{TTLSeconds: 600, Limit: 1}, Signin: &config.Limit{TTLSeconds: 30, Limit: 1}}, &observer{})
	var order []string
	for _, l := range limiters {
		order = append(order, l.suffix)
	}
	if got := strings.Join(order, ","); got != "-signin,,-sms,-survey" {
		t.Errorf("순서 %q", got)
	}
}

func TestServicePath(t *testing.T) {
	for path, want := range map[string]string{"/auth/%73ignin": "/auth/signin", "/auth/signin;x/y": "/auth/signin", "/auth/signin//": "/auth/signin", "/": "", "/a%2Fb": "/a/b"} {
		if got := servicePath(path); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}
