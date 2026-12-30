// Package request 는 요청 하나를 해석한 값(View)을 담는다. 입구에서 한 번만 만들고, 뒤의 모든 단계가
// 이 값을 쓴다. 단계마다 URL 을 다시 해석하면 차단, 인증, 라우팅이 서로 다른 경로를 볼 수 있다.
package request

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"gateway-go/internal/js"
)

// View 는 요청 하나의 해석 결과다. 요청을 처리하는 고루틴만 읽고 쓴다.
type View struct {
	// Path 는 클라이언트가 보낸 그대로의 경로다(퍼센트 인코딩을 풀지 않음). Express 의 req.path 와 같다.
	Path string
	// Query 는 "?" 부터 시작하는 원문이다. 없으면 빈 문자열이다.
	Query string
	// App 은 라우팅 표가 고른 Eureka 앱 이름이다. 맞는 접두사가 없으면 빈 문자열이다.
	App string
	// UserID 와 Role 은 검증된 토큰에서 온 값이다. auth 패키지만 쓴다.
	UserID, Role string
	// Target 은 요청을 보낼 인스턴스의 "ip:port" 다. 고르기 전에는 빈 문자열이다.
	Target string
	// ClientLeft 는 응답을 쓰기 전에 클라이언트가 떠난 것을 알았다는 뜻이다. 답은 버려지므로 그 상태로 기록하지 않는다.
	ClientLeft bool
}

type contextKey struct{}

// With 는 v 를 담은 요청을 돌려준다.
func With(r *http.Request, v *View) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), contextKey{}, v))
}

// From 은 입구에서 넣은 View 를 꺼낸다.
func From(r *http.Request) *View {
	return r.Context().Value(contextKey{}).(*View)
}

// ErrRawByte 는 요청 줄에 퍼센트 인코딩하지 않은 비ASCII 바이트가 있다는 뜻이다. Node 는 이런 요청을 400 으로 끊는다.
var ErrRawByte = errors.New("raw non-ASCII byte in request target")

// DecodeError 는 UTF-8 로 풀 수 없는 경로 조각을 알린다. NestJS 는 400 으로 답한다.
type DecodeError struct{ Segment string }

func (e *DecodeError) Error() string { return "Failed to decode param '" + e.Segment + "'" }

// Parse 는 요청 줄의 원문에서 View 를 만든다. r.URL 은 원문을 고쳐 쓸 수 있어 쓰지 않는다. 오류여도 기록에 쓸 View 를 돌려준다.
func Parse(r *http.Request) (*View, error) {
	target, _, _ := strings.Cut(r.RequestURI, "#")
	if !strings.HasPrefix(target, "/") {
		// absolute-form("GET http://host/path")은 호스트를 버리고 경로만 쓴다.
		if _, rest, ok := strings.Cut(target, "://"); ok {
			target = "/"
			if i := strings.IndexAny(rest, "/?"); i >= 0 {
				target = "/" + strings.TrimPrefix(rest[i:], "/")
			}
		}
	}
	v := &View{Path: target}
	if i := strings.IndexByte(target, '?'); i >= 0 {
		v.Path, v.Query = target[:i], target[i:]
	}
	if strings.ContainsFunc(r.RequestURI, func(c rune) bool { return c >= utf8.RuneSelf }) {
		return v, ErrRawByte
	}
	for segment := range strings.SplitSeq(v.Path, "/") {
		if _, ok := decode(segment); !ok {
			return v, &DecodeError{segment}
		}
	}
	return v, nil
}

// decode 는 decodeURIComponent 와 같다. url.PathUnescape 는 잘못된 UTF-8 을 받아들이므로 따로 검사한다.
func decode(s string) (string, bool) {
	out, err := url.PathUnescape(s)
	return out, err == nil && utf8.ValidString(out)
}

const maxDecodeRounds = 3

// Blocked 는 절대 서비스로 보내지 않을 경로인지 알린다. 라우팅 표와 무관하게 `internal`, `.`, `..` 조각이 있으면 막는다.
// 백엔드가 보게 될 값과 비교하려고 퍼센트 인코딩을 여러 번 풀고 `;matrix` 꼬리를 뗀다. 풀 수 없는 경로도 막는다.
func Blocked(path string) bool {
	for range maxDecodeRounds {
		next, ok := decode(path)
		if !ok {
			return true
		}
		if next == path {
			break
		}
		path = next
	}
	path = strings.ReplaceAll(strings.ToLower(path), `\`, "/")
	for segment := range strings.SplitSeq(path, "/") {
		segment, _, _ = strings.Cut(segment, ";")
		switch strings.TrimFunc(segment, js.IsSpace) {
		case "internal", ".", "..":
			return true
		}
	}
	return false
}

// HasPrefix 는 경로 조각 단위로 접두사를 비교한다. "/auth" 는 "/auth/login" 에 맞고 "/authorized" 에는 맞지 않는다.
func HasPrefix(path, prefix string) bool {
	rest, ok := strings.CutPrefix(path, prefix)
	return ok && (rest == "" || rest[0] == '/' || strings.HasSuffix(prefix, "/"))
}
