package gateway

import (
	"io"
	"net/http"
	"testing"

	"gateway-go/internal/config"
)

// ---- participant-browser.e2e-spec.ts 의 CORS ----

const front, foreign = "Origin: https://expo.example.com", "Origin: https://evil.example.net"

func startCORS(t *testing.T, handle http.HandlerFunc) (string, *stub) {
	up := newStub(t, handle)
	return startConfigured(t, `["/"]`, instances(up.instance()), func(cfg *config.Config) {
		cfg.AllowedOrigins = []string{"https://expo.example.com"}
		cfg.RateLimit.Default.Limit = 5
	}), up
}

func TestCORSPreflight(t *testing.T) {
	addr, up := startCORS(t, nil)
	// 한도(5)보다 많이 보내도 막히지 않는다. preflight 는 세지 않는다.
	res := wantStatuses(t, addr, req("OPTIONS", "/forms/1", front, "Access-Control-Request-Method: POST", "Access-Control-Request-Headers: content-type"), 204, 204, 204, 204, 204, 204)
	wantHeaders(t, res, map[string]string{
		"Access-Control-Allow-Origin": "https://expo.example.com", "Access-Control-Allow-Credentials": "true", "Access-Control-Allow-Methods": "GET, POST, PUT, PATCH, DELETE",
		"Access-Control-Allow-Headers": "Authorization, Content-Type, X-CSRF-TOKEN, X-XSRF-TOKEN, Idempotency-Key", "Access-Control-Max-Age": "600",
		"Access-Control-Expose-Headers": "", "Vary": "Origin", "X-RateLimit-Limit": "",
	})
	if got := up.take(); len(got) != 0 {
		t.Errorf("preflight 가 전달됐다: %+v", got)
	}
}

func TestCORSRejectsForeignWrites(t *testing.T) {
	addr, up := startCORS(t, nil)
	for _, raw := range []string{
		req("OPTIONS", "/forms", foreign, "Access-Control-Request-Method: DELETE"),
		req("POST", "/forms", foreign, "Content-Length: 0"), req("DELETE", "/forms", foreign), req("PUT", "/forms", foreign, "Content-Length: 0"), req("PATCH", "/forms", foreign, "Content-Length: 0"),
		req("POST", "/forms", "Origin: null", "Content-Length: 0"), req("POST", "/forms", "Origin:", "Content-Length: 0"), req("POST", "/forms", front, foreign, "Content-Length: 0"),
		req("POST", "/forms", "Origin: https://expo.example.com.evil.net", "Content-Length: 0"),
	} {
		res, body := send(t, addr, raw)
		wantResponse(t, raw, res, body, 403, `{"message":"Forbidden"}`)
		wantHeaders(t, res, map[string]string{"Access-Control-Allow-Origin": "", "Access-Control-Allow-Credentials": "", "Vary": "Origin"})
	}
	if got := up.take(); len(got) != 0 {
		t.Errorf("막아야 할 요청이 전달됐다: %+v", got)
	}
	// 읽기 요청은 지나가지만 CORS 헤더가 없어 브라우저가 본문을 주지 않는다. Origin 이 없으면 브라우저의 요청이 아니다.
	wantHeaders(t, wantStatuses(t, addr, req("GET", "/forms", foreign), 200), map[string]string{"Access-Control-Allow-Origin": "", "Vary": "Origin"})
	wantHeaders(t, wantStatuses(t, addr, req("DELETE", "/forms"), 200), map[string]string{"Access-Control-Allow-Origin": "", "Vary": "Origin"})
}

// CORS 헤더는 게이트웨이만 정한다. 서비스의 상태 코드, 본문, 쿠키는 그대로 보낸다. 1xx 응답을 먼저 보내도 헤더가 남아야 한다.
func TestCORSOwnsResponseHeaders(t *testing.T) {
	vary := "Accept-Encoding"
	addr, _ := startCORS(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusEarlyHints)
		h := w.Header()
		h["Set-Cookie"] = []string{"a=1; HttpOnly", "b=2"}
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Access-Control-Allow-Private-Network", "true")
		h.Set("X-CSRF-TOKEN", "csrf-1")
		if vary != "" {
			h.Set("Vary", vary)
		}
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"code":"APPLICATION_CONFLICT"}`)
	})
	for _, tc := range []struct{ upstream, want string }{{"Accept-Encoding", "Accept-Encoding, Origin"}, {"", "Origin"}, {"*", "*"}, {"origin, Accept", "origin, Accept"}} {
		vary = tc.upstream
		res := wantStatuses(t, addr, req("POST", "/forms", front, "Content-Length: 0"), 409)
		wantHeaders(t, res, map[string]string{
			"Access-Control-Allow-Origin": "https://expo.example.com", "Access-Control-Allow-Credentials": "true", "Access-Control-Allow-Private-Network": "",
			"Access-Control-Expose-Headers": "X-CSRF-TOKEN, Retry-After-participantAuthCode", "X-CSRF-TOKEN": "csrf-1", "Set-Cookie": "a=1; HttpOnly|b=2", "Vary": tc.want, "X-RateLimit-Limit": "5",
		})
	}
}

// 게이트웨이가 만든 오류도 허용한 origin 이면 브라우저가 읽을 수 있어야 한다.
func TestCORSCoversGatewayErrors(t *testing.T) {
	addr := startConfigured(t, `[]`, instances(), func(cfg *config.Config) {
		cfg.AllowedOrigins, cfg.RateLimit.Default.Limit = []string{"https://expo.example.com"}, 1
	})
	for _, status := range []int{401, 429} {
		wantHeaders(t, wantStatuses(t, addr, req("GET", "/forms", front), status), map[string]string{"Access-Control-Allow-Origin": "https://expo.example.com", "Vary": "Origin"})
	}
}

func TestCORSOff(t *testing.T) {
	up := newStub(t, func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("Access-Control-Allow-Origin", "*") })
	addr := start(t, `["/"]`, instances(up.instance()))
	wantHeaders(t, wantStatuses(t, addr, req("POST", "/forms", foreign, "Content-Length: 0"), 200), map[string]string{"Access-Control-Allow-Origin": "*", "Vary": ""})
}
