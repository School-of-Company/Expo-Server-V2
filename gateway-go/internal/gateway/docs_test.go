package gateway

import (
	"encoding/base64"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"gateway-go/internal/config"
	"gateway-go/internal/metrics"
)

// ---- docs.e2e-spec.ts ----

const attendanceDocs = "/attendance/v3/api-docs"

var docsPaths = []string{"/docs", "/docs/", "/docs/config.json", "/docs/swagger-initializer.js", "/docs/assets/swagger-ui.css", "/docs/assets/swagger-ui-bundle.js", "/docs/assets/swagger-ui-standalone-preset.js", "/docs/assets/favicon-16x16.png", "/docs/assets/favicon-32x32.png"}

func openDocs() *config.Docs {
	return &config.Docs{Title: "Expo API <문서>", Services: []config.DocsService{{Name: "참여", URL: attendanceDocs}}, TryItOut: true}
}

func startDocs(t *testing.T, docs *config.Docs) (string, *stub) {
	up := newStub(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"openapi":"3.0.1"}`))
	})
	addr := startObserved(t, `["GET /attendance/v3/api-docs"]`, instances(up.instance()), slog.New(slog.DiscardHandler), Telemetry{Metrics: metrics.New()}, docs)
	return addr, up
}

func ask(t *testing.T, addr, line string, headers ...string) (*http.Response, string) {
	t.Helper()
	method, target, _ := strings.Cut(line, " ")
	res, body := send(t, addr, req(method, target, headers...))
	if res == nil {
		t.Fatalf("%s: %s", line, body)
	}
	return res, body
}

func wantNotForwarded(t *testing.T, up *stub) {
	t.Helper()
	if got := up.take(); len(got) != 0 {
		t.Errorf("서비스로 전달됐다: %+v", got)
	}
}

func TestDocsOff(t *testing.T) {
	addr, up := startDocs(t, nil)
	for _, path := range docsPaths {
		res, body := ask(t, addr, "GET "+path)
		wantResponse(t, path, res, body, 401, unauthorized)
		res, body = ask(t, addr, "GET "+path, bearer(nil))
		wantResponse(t, path, res, body, 404, notFound)
	}
	wantNotForwarded(t, up)
}

func TestDocsPages(t *testing.T) {
	addr, up := startDocs(t, openDocs())
	for path, want := range map[string]struct{ contentType, contains string }{
		"/docs":                                        {"text/html; charset=utf-8", `<div id="swagger-ui">`},
		"/docs/?x=1":                                   {"text/html; charset=utf-8", `<div id="swagger-ui">`},
		"/docs/swagger-initializer.js":                 {"text/javascript; charset=utf-8", "requestInterceptor"},
		"/docs/assets/swagger-ui.css":                  {"text/css; charset=utf-8", ".swagger-ui"},
		"/docs/assets/swagger-ui-bundle.js":            {"text/javascript; charset=utf-8", "SwaggerUIBundle"},
		"/docs/assets/swagger-ui-standalone-preset.js": {"text/javascript; charset=utf-8", "SwaggerUIStandalonePreset"},
		"/docs/assets/favicon-32x32.png":               {"image/png", "PNG"},
	} {
		res, body := ask(t, addr, "GET "+path)
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != want.contentType || !strings.Contains(body, want.contains) {
			t.Errorf("%s: %d %q", path, res.StatusCode, res.Header.Get("Content-Type"))
		}
		if head, body := ask(t, addr, "HEAD "+path); head.StatusCode != 200 || body != "" || head.ContentLength != res.ContentLength {
			t.Errorf("HEAD %s: %d, Content-Length %d", path, head.StatusCode, head.ContentLength)
		}
	}
	res, body := ask(t, addr, "GET /docs/config.json")
	wantResponse(t, "config.json", res, body, 200, `{"title":"Expo API <문서>","services":[{"name":"참여","url":"/attendance/v3/api-docs"}],"tryItOut":true}`)
	if got := res.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("config.json: Cache-Control %q", got)
	}
	// 큰 파일은 한 시간 동안 다시 받지 않고, 그 뒤에도 바뀌지 않았으면 본문을 보내지 않는다.
	res, _ = ask(t, addr, "GET /docs/assets/swagger-ui-bundle.js")
	if res.Header.Get("Cache-Control") != "public, max-age=3600" {
		t.Errorf("정적 파일: Cache-Control %q", res.Header.Get("Cache-Control"))
	}
	if res, body := ask(t, addr, "GET /docs/assets/swagger-ui-bundle.js", "If-None-Match: "+res.Header.Get("ETag")); res.StatusCode != 304 || body != "" {
		t.Errorf("If-None-Match: %d", res.StatusCode)
	}
	wantNotForwarded(t, up)
}

func TestDocsDefaultTitle(t *testing.T) {
	docs := openDocs()
	docs.Title = ""
	addr, _ := startDocs(t, docs)
	if _, body := ask(t, addr, "GET /docs/config.json"); !strings.HasPrefix(body, `{"title":"API 문서",`) {
		t.Errorf("%s", body)
	}
}

func TestDocsOpenNothingElse(t *testing.T) {
	addr, up := startDocs(t, openDocs())
	for _, path := range []string{"/docs/assets/LICENSE", "/docs/assets/swagger-ui-bundle.js.map", "/docs/assets/..%2Findex.html", "/docs/../docs/index.html", "/docs/index.html", "/docs/nothing?x=1", "/docs/assets"} {
		res, body := ask(t, addr, "GET "+path)
		wantResponse(t, path, res, body, 404, `{"message":"Cannot GET `+path+`","error":"Not Found","statusCode":404}`)
	}
	// 쓰기 요청, 등록하지 않은 경로, 이름이 비슷한 경로는 토큰이 필요하다.
	for _, line := range []string{"POST /docs", "DELETE /docs/config.json", "OPTIONS /docs", "GET /docsx", "GET /attendance/entries", "GET /attendance/v3/api-docs/other", "POST /attendance/v3/api-docs", "GET /swagger-ui.html"} {
		res, body := ask(t, addr, line)
		wantResponse(t, line, res, body, 401, unauthorized)
	}
	res, body := ask(t, addr, "POST /docs", bearer(nil))
	wantResponse(t, "토큰이 있는 POST /docs", res, body, 404, `{"message":"Cannot POST /docs","error":"Not Found","statusCode":404}`)
	wantNotForwarded(t, up)

	// 자격 증명을 두지 않으면 서비스의 JSON 은 publicPaths 를 따른다.
	if res, body := ask(t, addr, "GET "+attendanceDocs); res.StatusCode != 200 || body != `{"openapi":"3.0.1"}` {
		t.Errorf("서비스 문서: %d %q", res.StatusCode, body)
	}
	if got := up.take(); len(got) != 1 || got[0].target != "GET "+attendanceDocs {
		t.Errorf("서비스가 받은 요청 %+v", got)
	}
}

func basic(username, password string) string {
	return "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+password))
}

func TestDocsBasicAuth(t *testing.T) {
	docs := openDocs()
	docs.TryItOut = false
	docs.BasicAuth = &config.BasicAuth{Username: "docs-reader", Password: "correct:horse-한글"}
	valid := basic("docs-reader", "correct:horse-한글")
	addr, up := startDocs(t, docs)

	// publicPaths 에 있는 서비스 문서와 없는 파일도 자격 증명이 없으면 열리지 않는다.
	for _, path := range append([]string{attendanceDocs, "/docs/nothing"}, docsPaths...) {
		for name, header := range map[string]string{
			"없음": "X-A: 1", "틀린 비밀번호": basic("docs-reader", "wrong-password-123"), "틀린 이름": basic("someone", "correct:horse-한글"), "빈 값": basic("", ""),
			"base64 아님": "Authorization: Basic !!!", "콜론 없음": "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("no-colon")), "JWT": bearer(nil),
		} {
			res, body := ask(t, addr, "GET "+path, header)
			wantResponse(t, path+" "+name, res, body, 401, unauthorized)
			if got := res.Header.Get("WWW-Authenticate"); got != `Basic realm="docs", charset="UTF-8"` {
				t.Errorf("%s %s: WWW-Authenticate %q", path, name, got)
			}
		}
	}
	// 문서의 비밀번호로 다른 API 를 쓸 수 없다.
	for _, line := range []string{"GET /attendance/entries", "POST /docs", "POST " + attendanceDocs} {
		res, body := ask(t, addr, line, valid)
		wantResponse(t, line, res, body, 401, unauthorized)
	}
	wantNotForwarded(t, up)

	for _, path := range docsPaths {
		if res, body := ask(t, addr, "GET "+path, valid); res.StatusCode != 200 {
			t.Errorf("%s: %d %q", path, res.StatusCode, body)
		}
	}
	if _, body := ask(t, addr, "GET /docs/config.json", valid); !strings.HasSuffix(body, `"tryItOut":false}`) || strings.Contains(body, "docs-reader") {
		t.Errorf("config.json %s", body)
	}
	wantNotForwarded(t, up)

	// 서비스에는 문서의 비밀번호도, 클라이언트가 적은 신원도 보내지 않는다.
	for _, path := range []string{attendanceDocs, attendanceDocs + "?group=x"} {
		if res, _ := ask(t, addr, "GET "+path, valid, "X-User-Id: evil"); res.StatusCode != 200 {
			t.Errorf("%s: %d", path, res.StatusCode)
		}
		got := up.take()
		if len(got) != 1 || got[0].target != "GET "+path || got[0].header["Authorization"] != nil || got[0].header["X-User-Id"] != nil {
			t.Errorf("%s: 서비스가 받은 요청 %+v", path, got)
		}
	}
}
