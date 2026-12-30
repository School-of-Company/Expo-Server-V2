// Package redact 는 오류와 로그 글에서 상대가 보낸 내용을 지운다. net/http 와 net/textproto 는 받은 바이트를 %q 로 싣는다.
package redact

import (
	"errors"
	"log"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
)

var quoted = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

// Text 는 따옴표로 싼 부분을 지운다.
func Text(s string) string { return quoted.ReplaceAllLiteralString(s, `"..."`) }

type redacted struct{ error }

func (e redacted) Error() string { return Text(e.error.Error()) }
func (e redacted) Unwrap() error { return e.error }

// Error 는 http.Client 의 오류를 로그에 쓸 수 있게 한다. 리다이렉트로 받은 주소일 수 있는 URL 도 뺀다. errors.Is 는 그대로 쓸 수 있다.
func Error(err error) error {
	if failed, ok := errors.AsType[*url.Error](err); ok {
		err = failed.Err
	}
	return redacted{err}
}

type writer struct{ log *slog.Logger }

func (w writer) Write(p []byte) (int, error) {
	w.log.Warn(Text(strings.TrimSuffix(string(p), "\n")))
	return len(p), nil
}

// Logger 는 net/http 가 쓰는 로거다. Transport 는 유휴 연결에 온 응답 본문까지 쓴다.
func Logger(to *slog.Logger) *log.Logger { return log.New(writer{to}, "", 0) }
