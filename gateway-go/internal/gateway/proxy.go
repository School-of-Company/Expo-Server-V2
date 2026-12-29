package gateway

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"gateway-go/internal/request"
	"gateway-go/internal/respond"
	"gateway-go/internal/upstream"
)

const (
	// upstreamMaxConns 는 인스턴스 하나에 여는 연결 수의 한도다. 넘는 요청은 빈 연결을 기다린다.
	upstreamMaxConns = 512
	// upstreamIdleTimeout 은 서비스의 keep-alive 시간(Node 5초)보다 짧아야 한다. 길면 서비스가 막 닫은 연결로 요청을 보낸다.
	upstreamIdleTimeout    = 4 * time.Second
	upstreamConnectTimeout = 2 * time.Second

	// maxBufferedBody 이하의 본문은 인스턴스를 고르기 전에 읽어 둔다. 더 크거나 길이를 모르는 본문은 바로 흘려보낸다.
	maxBufferedBody = 64 << 10
)

var (
	// untrustedHeaders 는 게이트웨이나 내부 서비스만 정할 수 있는 헤더다. 공개 경로를 포함해 모든 요청에서 클라이언트 값을 지운다.
	untrustedHeaders = []string{"X-User-Id", "X-User-Role", "X-Internal-Token", "X-Bff-Token", "Traceparent", "Tracestate"}

	// restoredHeaders 는 ReverseProxy 가 지우거나 `Connection` 으로 지울 수 있지만 NestJS 는 그대로 넘기는 헤더다.
	restoredHeaders = []string{"Authorization", "Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto"}

	// singletonHeaders 는 여러 줄로 와도 Node 가 첫 줄만 쓰는 헤더다. 다 넘기면 게이트웨이와 서비스가 다른 값을 볼 수 있다.
	singletonHeaders = []string{"Authorization", "Content-Type", "From", "If-Modified-Since", "If-Unmodified-Since", "Max-Forwards", "Referer", "User-Agent"}
)

// forward 는 인스턴스를 골라 요청을 보낸다. 재시도, 격리, 벌크헤드(#137)는 여기에 더한다.
func forward(balancer *upstream.Balancer, proxy http.Handler, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		view := request.From(r)
		if view.App == "" || request.Blocked(view.Path) {
			respond.JSON(w, http.StatusNotFound, respond.Error{Message: "Not Found"})
			return
		}
		if r.ContentLength > 0 && r.ContentLength <= maxBufferedBody {
			// net/http 는 본문을 끝까지 읽은 뒤에야 클라이언트가 떠난 것을 알아챈다. 읽어 두지 않으면 인스턴스를 고르는 동안
			// 떠난 클라이언트의 요청이 전달되고, 사용자가 다시 시도하면 같은 일이 두 번 처리된다.
			body, err := io.ReadAll(r.Body)
			if err != nil {
				badRequest(w)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		target, err := balancer.Pick(r.Context(), view.App)
		if err != nil {
			abortIfClientLeft(r)
			log.Error("Could not pick an instance", "app", view.App, "error", err.Error())
			if errors.Is(err, upstream.ErrNoHealthyInstance) {
				respond.JSON(w, http.StatusServiceUnavailable, respond.Error{Message: "Service Unavailable"})
			} else {
				respond.JSON(w, http.StatusBadGateway, respond.Error{Message: "Bad Gateway"})
			}
			return
		}
		view.Target = target

		// ReverseProxy 가 요청을 복사하기 전에 지운다. Upgrade 가 남으면 연결을 터널로 바꾸고, Expect 는 서버가 이미 처리했다.
		r.Header.Del("Upgrade")
		r.Header.Del("Expect")
		r.Body = &clientBody{ReadCloser: r.Body}
		proxy.ServeHTTP(w, r)
	})
}

func newProxy(log *slog.Logger) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite:       rewrite,
		Transport:     newTransport(),
		FlushInterval: -1, // 받은 조각을 바로 보낸다
		ErrorLog:      slog.NewLogLogger(log.Handler(), slog.LevelWarn),
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if body, ok := r.Body.(*clientBody); ok && body.failed.Load() {
				badRequest(w)
				return
			}
			abortIfClientLeft(r)
			view := request.From(r)
			log.Error("Upstream request failed", "app", view.App, "target", view.Target, "error", err.Error())
			respond.JSON(w, http.StatusBadGateway, respond.Error{Message: "Bad Gateway"})
		},
	}
}

// clientBody 는 요청 본문을 읽다 난 오류를 기억한다. Transport 는 이 오류와 서비스의 오류를 구별해 주지 않는다.
type clientBody struct {
	io.ReadCloser
	failed atomic.Bool
}

func (b *clientBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	// 서비스 쪽이 먼저 실패하면 Transport 가 본문을 닫는다. 그 뒤의 읽기 오류는 클라이언트 잘못이 아니다.
	if err != nil && err != io.EOF && !errors.Is(err, http.ErrBodyReadAfterClose) {
		b.failed.Store(true)
	}
	return n, err
}

func newTransport() *http.Transport {
	return &http.Transport{
		// Proxy 를 비워 HTTP_PROXY 를 따르지 않는다. 응답 헤더 제한 시간은 #137 에서 정한다.
		DialContext:         (&net.Dialer{Timeout: upstreamConnectTimeout}).DialContext,
		MaxConnsPerHost:     upstreamMaxConns,
		MaxIdleConnsPerHost: upstreamMaxConns,
		IdleConnTimeout:     upstreamIdleTimeout,
		DisableCompression:  true, // 켜 두면 Accept-Encoding 을 붙이고 응답의 압축을 푼다
	}
}

// rewrite 는 서비스로 보낼 요청을 만든다. ReverseProxy 가 hop-by-hop 헤더를 지운 뒤에 불린다.
func rewrite(pr *httputil.ProxyRequest) {
	view, out := request.From(pr.In), pr.Out

	query, hasQuery := strings.CutPrefix(view.Query, "?")
	out.URL = &url.URL{Scheme: "http", Host: view.Target, Opaque: view.Path, RawQuery: query, ForceQuery: hasQuery}
	if strings.HasPrefix(view.Path, "//") {
		// Opaque 가 "//" 로 시작하면 net/url 이 앞에 "http:" 를 붙인다.
		path, _ := url.PathUnescape(view.Path)
		out.URL.Opaque, out.URL.Path, out.URL.RawPath = "", path, view.Path
	}
	out.Host = ""     // Host 헤더는 인스턴스 주소다
	out.Trailer = nil // 트레일러로 신원 헤더를 보낼 수 없게 한다

	for _, name := range restoredHeaders {
		if values := pr.In.Header[name]; values != nil {
			out.Header[name] = values
		}
	}
	for _, name := range singletonHeaders {
		if values := out.Header[name]; len(values) > 1 {
			out.Header[name] = values[:1]
		}
	}

	// 신원은 마지막에 쓴다. 먼저 쓰면 `Connection: X-User-Id` 로 지울 수 있다.
	for _, name := range untrustedHeaders {
		out.Header.Del(name)
	}
	if view.UserID != "" {
		out.Header.Set("X-User-Id", view.UserID)
	}
	if view.Role != "" {
		out.Header.Set("X-User-Role", view.Role)
	}
}

// abortIfClientLeft 는 클라이언트가 떠났으면 응답과 오류 로그 없이 끝낸다. 서비스 장애가 아니다.
func abortIfClientLeft(r *http.Request) {
	if r.Context().Err() != nil {
		panic(http.ErrAbortHandler)
	}
}
