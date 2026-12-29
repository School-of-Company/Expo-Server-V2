// Package respond 는 게이트웨이가 직접 만드는 JSON 응답을 쓴다. 모양은 NestJS 게이트웨이와 같다.
package respond

import (
	"encoding/json"
	"net/http"
)

// Error 는 오류 응답 본문이다. 필드 순서가 곧 JSON 순서다.
type Error struct {
	Message    string `json:"message"`
	Error      string `json:"error,omitempty"`
	StatusCode int    `json:"statusCode,omitempty"`
}

// JSON 은 body 를 status 로 쓴다.
func JSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(noNewline{w})
	encoder.SetEscapeHTML(false) // 메시지에 든 URL 의 <, >, & 를 그대로 둔다
	_ = encoder.Encode(body)     // 실패는 클라이언트가 떠난 경우뿐이다
}

// noNewline 은 Encoder 가 끝에 붙이는 줄바꿈을 뺀다. Encoder 는 값 하나를 Write 한 번으로 쓴다.
type noNewline struct{ http.ResponseWriter }

func (w noNewline) Write(p []byte) (int, error) {
	_, err := w.ResponseWriter.Write(p[:len(p)-1])
	return len(p), err
}
