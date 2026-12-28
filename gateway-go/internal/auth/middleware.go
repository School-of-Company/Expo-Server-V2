// Package auth 는 공개 경로를 판정하고 액세스 토큰을 검증한다.
package auth

import (
	"net/http"
	"strings"
	"time"

	"gateway-go/internal/request"
	"gateway-go/internal/respond"
)

// Require 는 공개 경로가 아니면 유효한 토큰을 요구하고, 검증한 신원을 request.View 에 적는다.
// 공개 경로에서는 토큰이 있어도 읽지 않는다. 그래서 공개 경로의 요청에는 신원이 없다.
func Require(verifier *Verifier, public PublicPaths, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		view := request.From(r)
		if !public.Match(r.Method, view.Path) {
			token, isBearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !isBearer {
				unauthorized(w)
				return
			}
			identity, err := verifier.Verify(token, time.Now())
			if err != nil {
				unauthorized(w)
				return
			}
			view.UserID, view.Role = identity.UserID, identity.Role
		}
		next.ServeHTTP(w, r)
	})
}

func unauthorized(w http.ResponseWriter) {
	respond.JSON(w, http.StatusUnauthorized, respond.Error{Message: "Unauthorized", StatusCode: http.StatusUnauthorized})
}
