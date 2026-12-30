package gateway

import (
	"net/http"
	"slices"
	"strings"

	"gateway-go/internal/respond"
)

const (
	corsAllowedMethods = "GET, POST, PUT, PATCH, DELETE"
	// corsAllowedHeaders 에 더하는 것은 API 를 바꾸는 결정이다. 브라우저가 다른 origin 에서 보낼 수 있는 헤더가 늘어난다.
	corsAllowedHeaders = "Authorization, Content-Type, X-CSRF-TOKEN, X-XSRF-TOKEN, Idempotency-Key"
	corsExposedHeaders = "X-CSRF-TOKEN, Retry-After-participantAuthCode"
	corsMaxAge         = "600"
)

// cors 는 허용한 origin 에만 CORS 헤더를 붙이고, 허용하지 않은 origin 의 쓰기 요청을 403 으로 막는다. 브라우저는 다른 사이트에서 보내는
// 쓰기 요청에 항상 Origin 을 붙이므로, 다른 사이트가 사용자의 세션 쿠키로 쓰는 일을 막는다. Origin 이 없는 요청(앱, 서버)은 지나간다.
func cors(allowed []string, next http.Handler) http.Handler {
	if allowed == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		values, sent := r.Header["Origin"]
		origin := strings.Join(values, ", ") // 여러 줄이면 허용한 값과 같을 수 없다
		trusted := sent && slices.Contains(allowed, origin)
		_, asks := r.Header["Access-Control-Request-Method"]
		preflight := sent && asks && r.Method == http.MethodOptions

		w.(*response).onHeader(func(header http.Header) {
			ownCORS(header)
			if !trusted {
				return
			}
			header.Set("Access-Control-Allow-Origin", origin)
			header.Set("Access-Control-Allow-Credentials", "true")
			if preflight {
				header.Set("Access-Control-Allow-Methods", corsAllowedMethods)
				header.Set("Access-Control-Allow-Headers", corsAllowedHeaders)
				header.Set("Access-Control-Max-Age", corsMaxAge)
			} else {
				header.Set("Access-Control-Expose-Headers", corsExposedHeaders)
			}
		})
		switch {
		case preflight && trusted:
			w.WriteHeader(http.StatusNoContent)
		case sent && !trusted && (preflight || isWrite(r.Method)):
			respond.JSON(w, http.StatusForbidden, respond.Error{Message: "Forbidden"})
		default:
			next.ServeHTTP(w, r)
		}
	})
}

func isWrite(method string) bool {
	switch strings.ToUpper(method) {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

// ownCORS 는 서비스가 보낸 CORS 헤더를 지우고 Vary 에 Origin 을 더한다. CORS 헤더는 게이트웨이만 정한다. 서비스의 값과 섞이면
// 브라우저가 응답을 거부한다.
func ownCORS(header http.Header) {
	for name := range header {
		if strings.HasPrefix(name, "Access-Control-") {
			delete(header, name)
		}
	}
	vary := strings.Join(header["Vary"], ", ")
	isOrigin := func(field string) bool { return strings.EqualFold(strings.TrimSpace(field), "Origin") }
	switch {
	case vary == "":
		header.Set("Vary", "Origin")
	case strings.TrimSpace(vary) != "*" && !slices.ContainsFunc(strings.Split(vary, ","), isOrigin):
		header.Set("Vary", vary+", Origin")
	}
}
