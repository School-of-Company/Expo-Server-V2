package gateway

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"net/http"
	"strings"
	"time"

	"gateway-go/internal/config"
	"gateway-go/internal/request"
	"gateway-go/internal/respond"
)

// swaggerUIVersion 을 올릴 때는 npm 의 swagger-ui-dist 에서 docs/assets 의 파일을 모두 바꾼다. 브라우저 캐시의 ETag 로도 쓴다.
const swaggerUIVersion = "5.33.1"

//go:embed docs
var docsFiles embed.FS

// docsPages 는 문서 화면의 파일이다. 여기 없는 경로는 404 다. 형식을 적어 두는 이유는 서버의 MIME 표에 따라 달라지지 않게 하기 위해서다.
var docsPages = map[string]struct{ file, contentType string }{
	"/docs":                                        {"docs/index.html", "text/html; charset=utf-8"},
	"/docs/swagger-initializer.js":                 {"docs/swagger-initializer.js", "text/javascript; charset=utf-8"},
	"/docs/assets/swagger-ui.css":                  {"docs/assets/swagger-ui.css", "text/css; charset=utf-8"},
	"/docs/assets/swagger-ui-bundle.js":            {"docs/assets/swagger-ui-bundle.js", "text/javascript; charset=utf-8"},
	"/docs/assets/swagger-ui-standalone-preset.js": {"docs/assets/swagger-ui-standalone-preset.js", "text/javascript; charset=utf-8"},
	"/docs/assets/favicon-16x16.png":               {"docs/assets/favicon-16x16.png", "image/png"},
	"/docs/assets/favicon-32x32.png":               {"docs/assets/favicon-32x32.png", "image/png"},
}

// authorizeDocs 는 문서 화면과 서비스의 OpenAPI JSON 을 JWT 대신 문서 전용 자격 증명으로 연다. 통과한 요청은 auth.Require 를 건너뛰고
// open 으로 간다. 나머지 요청은 next 로 간다.
func authorizeDocs(docs *config.Docs, observer *observer, open, next http.Handler) http.Handler {
	if docs == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := request.From(r).Path
		page := isDocs(path)
		switch {
		case r.Method != http.MethodGet && r.Method != http.MethodHead, !page && !observer.isDocsSource(path):
			next.ServeHTTP(w, r)
		case docs.BasicAuth != nil:
			if !matchesBasicAuth(r, docs.BasicAuth) {
				w.Header().Set("WWW-Authenticate", `Basic realm="docs", charset="UTF-8"`)
				respond.JSON(w, http.StatusUnauthorized, respond.Error{Message: "Unauthorized", StatusCode: http.StatusUnauthorized})
				return
			}
			r.Header.Del("Authorization") // 문서의 비밀번호를 서비스로 보내지 않는다
			open.ServeHTTP(w, r)
		case page:
			open.ServeHTTP(w, r)
		default: // 자격 증명을 두지 않으면 서비스의 JSON 은 publicPaths 를 따른다
			next.ServeHTTP(w, r)
		}
	})
}

// matchesBasicAuth 는 어느 쪽이 틀렸는지 응답 시간으로 드러나지 않게 두 값을 모두 비교한다. 길이가 달라도 같도록 해시를 비교한다.
func matchesBasicAuth(r *http.Request, want *config.BasicAuth) bool {
	username, password, ok := r.BasicAuth()
	same := func(a, b string) int {
		x, y := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
		return subtle.ConstantTimeCompare(x[:], y[:])
	}
	return ok && same(username, want.Username)&same(password, want.Password) == 1
}

// serveDocs 는 문서 화면에 답한다. 설정값은 HTML 에 끼워 넣지 않고 config.json 으로만 준다. 그래서 서비스 이름으로 스크립트를 넣을 수 없다.
func serveDocs(docs *config.Docs, next http.Handler) http.Handler {
	if docs == nil {
		return next
	}
	type service struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	}
	settings := struct {
		Title    string    `json:"title"`
		Services []service `json:"services"`
		TryItOut bool      `json:"tryItOut"`
	}{docs.Title, nil, docs.TryItOut}
	if settings.Title == "" {
		settings.Title = "API 문서"
	}
	for _, s := range docs.Services {
		settings.Services = append(settings.Services, service(s))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		view := request.From(r)
		if !isDocs(view.Path) {
			next.ServeHTTP(w, r)
			return
		}
		path := strings.TrimSuffix(view.Path, "/")
		page, found := docsPages[path]
		switch {
		case r.Method != http.MethodGet && r.Method != http.MethodHead:
			cannot(w, r.Method, view.Path+view.Query)
		case path == "/docs/config.json":
			w.Header().Set("Cache-Control", "no-store")
			respond.JSON(w, http.StatusOK, settings)
		case found:
			content, err := docsFiles.ReadFile(page.file)
			if err != nil {
				panic(err) // docsPages 에 적은 파일이 바이너리에 없는 코드 오류다
			}
			w.Header().Set("Content-Type", page.contentType)
			if strings.HasPrefix(path, "/docs/assets/") {
				w.Header().Set("Cache-Control", "public, max-age=3600")
				w.Header().Set("ETag", `"`+swaggerUIVersion+`"`)
			}
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(content))
		default:
			cannot(w, r.Method, view.Path+view.Query)
		}
	})
}
