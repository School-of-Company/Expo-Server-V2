// Package gateway 는 요청 처리 단계를 순서대로 잇는다. 단계의 순서는 New 한 곳에만 적는다.
package gateway

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"gateway-go/internal/auth"
	"gateway-go/internal/config"
	"gateway-go/internal/redact"
	"gateway-go/internal/request"
	"gateway-go/internal/respond"
	"gateway-go/internal/upstream"
)

// New 는 요청 처리 파이프라인을 만든다. 각 단계는 다음 단계를 받아 감싸는 함수이고, 아래에서 위로 읽으면 실행 순서다.
//
//	enter(추적, 로그, 메트릭) → ready → cors → rateLimit → (#139 문서) → auth.Require → health → forward
func New(cfg *config.Config, lookup upstream.LookupFunc, log *slog.Logger, telemetry Telemetry) (http.Handler, error) {
	verifier, err := auth.NewVerifier(cfg.JWTPublicKey)
	if err != nil {
		return nil, err
	}
	balancer := upstream.NewBalancer(lookup, cfg.Upstream, log.With("module", "Balancer"), telemetry.Metrics)
	observer := &observer{telemetry, log, cfg.Docs}

	handler := forward(balancer, newProxy(), log.With("module", "Proxy"), observer)
	handler = health(handler)
	handler = auth.Require(verifier, cfg.PublicPaths, handler)
	handler = rateLimit(cfg, observer, handler)
	handler = cors(cfg.AllowedOrigins, handler)
	handler = ready(handler)
	return enter(cfg.Prefixes, observer, handler), nil
}

// NewServer 의 시간과 크기 제한은 Node 의 기본값과 같다. ReadTimeout 은 요청을 다 받으면 net/http 가 풀어서 응답과 SSE 를 끊지 않는다.
func NewServer(handler http.Handler, log *slog.Logger) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 60 * time.Second,
		ReadTimeout:       requestTimeout,
		IdleTimeout:       6 * time.Second,
		// net/http 가 4KiB 를 더해 실제 한도는 16KiB 다.
		MaxHeaderBytes: 12 << 10,
		// "OPTIONS *" 도 다른 요청처럼 처리한다.
		DisableGeneralOptionsHandler: true,
		ErrorLog:                     redact.Logger(log.With("module", "Server")),
	}
}

// enter 는 요청을 한 번 해석해 request.View 를 만들고 요청의 기록을 시작한다. 뒤의 단계는 r.URL 을 읽지 않는다.
func enter(prefixes map[string]string, observer *observer, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			panic(http.ErrAbortHandler) // 터널을 열지 않는다. Node 처럼 응답 없이 끊는다.
		}
		view, err := request.Parse(r)
		view.App = resolve(prefixes, view.Path)
		answer := &response{ResponseWriter: w, close: len(r.TransferEncoding) > 0}
		r, observation := observer.begin(answer, r, view)
		answer.request = r
		defer observation.end()
		// 켜지 않으면 net/http 가 응답 헤더를 보내기 전에 남은 요청 본문을 읽는다. 그러면 거부 응답이 본문을 기다리고,
		// 서비스가 본문을 다 읽기 전에 답할 때 프록시가 보내던 본문을 가로챈다. 남은 본문은 응답을 보낸 뒤에 버린다.
		if err := http.NewResponseController(w).EnableFullDuplex(); err != nil {
			panic(err) // Unwrap 이 없는 ResponseWriter 로 감싼 코드 오류다
		}
		// 앞 요청이 남긴 쓰기 기한을 푼다. 핸들러가 끝나면 net/http 가 버퍼에 남은 응답을 보내므로 그때 다시 건다.
		client := http.NewResponseController(w)
		_ = client.SetWriteDeadline(time.Time{})
		defer limitWrite(client)
		w = answer
		if r.RequestURI == "*" {
			cannot(w, r.Method, "*")
			return
		}
		if decodeError, ok := errors.AsType[*request.DecodeError](err); ok {
			respond.JSON(w, http.StatusBadRequest, respond.Error{Message: decodeError.Error(), Error: "Bad Request", StatusCode: http.StatusBadRequest})
			return
		}
		if err != nil {
			refuse(w, http.StatusBadRequest)
			return
		}
		next.ServeHTTP(w, request.With(r, view))
	})
}

// limitWrite 는 남은 응답을 받아 가지 않는 클라이언트를 끊을 기한을 둔다. 없으면 연결과 고루틴이 계속 남는다.
func limitWrite(client *http.ResponseController) {
	_ = client.SetWriteDeadline(time.Now().Add(upstreamTimeout))
}

// response 는 마지막 응답 헤더를 보내기 직전에 헤더를 맞춘다. 먼저 넣어 두면 안 된다. ReverseProxy 가 1xx 응답을 받으면
// 그때까지 쌓인 헤더를 모두 지운다.
type response struct {
	http.ResponseWriter
	request *http.Request
	// close 는 Transfer-Encoding 이 있는 요청에서 참이다. Content-Length 와 함께 오면 앞의 프록시와 요청의 끝을 다르게 볼 수 있는데,
	// net/http 가 Content-Length 를 지워 구별할 수 없으므로 모두 답한 뒤 연결을 닫는다.
	close   bool
	traceID string
	edits   []func(http.Header)

	status int
	failed bool
}

// onHeader 는 마지막 응답 헤더를 보내기 직전에 부를 함수를 더한다. 서비스가 보낸 헤더도 이때 볼 수 있다.
func (w *response) onHeader(edit func(http.Header)) { w.edits = append(w.edits, edit) }

// Unwrap 은 http.ResponseController 가 원래 ResponseWriter 를 찾게 한다.
func (w *response) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *response) WriteHeader(status int) {
	if status < 200 {
		return // NestJS 처럼 1xx 응답은 넘기지 않는다
	}
	header := w.Header()
	if _, ok := header["Content-Type"]; !ok {
		header["Content-Type"] = nil // 키가 있으면 net/http 가 본문을 보고 추측하지 않는다
	}
	if w.close || draining(w.request) {
		header.Set("Connection", "close")
	}
	for _, edit := range w.edits {
		edit(header)
	}
	header.Set("X-Trace-Id", w.traceID)
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *response) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(p)
	w.failed = w.failed || (err != nil && !errors.Is(err, http.ErrBodyNotAllowed)) // HEAD 의 본문은 원래 버린다
	return n, err
}

// FlushError 에서야 작은 조각의 쓰기 실패를 알 수 있다.
func (w *response) FlushError() error {
	err := http.NewResponseController(w.ResponseWriter).Flush()
	w.failed = w.failed || err != nil
	return err
}

// refuse 는 HTTP 로 읽을 수 없거나(400) 다 오지 않은(408) 요청을 Node 처럼 본문 없이 답하고 끊는다.
func refuse(w http.ResponseWriter, status int) {
	w.Header().Set("Connection", "close")
	w.WriteHeader(status)
}

// resolve 는 가장 긴 접두사의 앱 이름을 고른다. 없으면 빈 문자열이다.
func resolve(prefixes map[string]string, path string) string {
	longest, app := "", ""
	for prefix, name := range prefixes {
		if len(prefix) >= len(longest) && request.HasPrefix(path, prefix) {
			longest, app = prefix, name
		}
	}
	return app
}

// ready 는 `GET /ready` 에 직접 답한다. 새 요청을 받아도 되는지만 알린다. 토큰은 필요 없고 publicPaths 도 보지 않는다.
// Eureka 상태는 넣지 않는다. Eureka 가 잠깐 멈추면 모든 게이트웨이가 함께 빠지게 된다.
func ready(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case !isReady(r, request.From(r)):
			next.ServeHTTP(w, r)
		case draining(r):
			respond.JSON(w, http.StatusServiceUnavailable, respond.Error{Message: "Service Unavailable"})
		default:
			respond.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
		}
	})
}

func isReady(r *http.Request, view *request.View) bool {
	return view.Path == "/ready" && isRead(r.Method)
}

func isRead(method string) bool { return method == http.MethodGet || method == http.MethodHead }

// health 는 `GET /health` 에 직접 답한다. 이 비교만 Express 라우팅처럼 대소문자를 구별하지 않는다.
// `/health` 의 다른 메서드와 하위 경로는 서비스로 보내지 않는다. NestJS 처럼 소문자 경로만 해당한다.
func health(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		view := request.From(r)
		switch {
		case isHealth(r, view):
			respond.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
		case request.HasPrefix(view.Path, "/health"):
			cannot(w, r.Method, view.Path+view.Query)
		default:
			next.ServeHTTP(w, r)
		}
	})
}

func isHealth(r *http.Request, view *request.View) bool {
	return strings.EqualFold(strings.TrimSuffix(view.Path, "/"), "/health") && isRead(r.Method)
}

// cannot 은 NestJS 가 처리할 컨트롤러가 없을 때 보내는 404 다.
func cannot(w http.ResponseWriter, method, target string) {
	respond.JSON(w, http.StatusNotFound, respond.Error{Message: "Cannot " + method + " " + target, Error: "Not Found", StatusCode: http.StatusNotFound})
}
