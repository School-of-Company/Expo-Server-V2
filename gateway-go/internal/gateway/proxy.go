package gateway

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"gateway-go/internal/request"
	"gateway-go/internal/respond"
	"gateway-go/internal/tracing"
	"gateway-go/internal/upstream"
)

const (
	// upstreamMaxConns 는 인스턴스 하나에 여는 연결 수의 한도다. 요청 수의 상한과 같아서 연결을 기다리는 요청이 없다.
	upstreamMaxConns = upstream.MaxInFlight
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

// forward 는 인스턴스를 골라 요청을 보낸다. 연결하지 못했고 본문이 없는 요청만 다른 인스턴스로 한 번 더 보낸다.
func forward(balancer *upstream.Balancer, proxy http.Handler, log *slog.Logger, observer *observer) http.Handler {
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
				view.ClientLeft = clientLeft(err)
				refuse(w, badBodyStatus(err))
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		// ReverseProxy 가 요청을 복사하기 전에 지운다. Upgrade 가 남으면 연결을 터널로 바꾸고, Expect 는 서버가 이미 처리했다.
		r.Header.Del("Upgrade")
		r.Header.Del("Expect")

		x, answered := newExchange(w, r, observer), false
		defer func() {
			if !answered {
				if err := x.failure(r); err != nil {
					x.logFailure(log, r, 0, err)
				}
			}
			x.finish(answered)
		}()
		if err := deliver(balancer, proxy, x, w, r); err != nil {
			x.fail(w, r, err, log)
		}
		answered = true
	})
}

// deliver 는 응답을 끝까지 전달하면 nil 을 돌려준다. 응답을 시작하지 못했으면 오류를 돌려준다.
func deliver(balancer *upstream.Balancer, proxy http.Handler, x *exchange, w http.ResponseWriter, r *http.Request) error {
	view := request.From(r)
	target, err := balancer.Pick(x.ctx, view.App)
	if err != nil {
		return err
	}
	x.startedAt = time.Now()
	if r.ContentLength < 0 || r.ContentLength > maxBufferedBody {
		r.Body = x.stream(r.Body)
	}
	for retried := false; ; retried = true {
		view.Target = target
		x.hold(func() { balancer.Connected(view.App, target) }, func() { balancer.Release(target) })
		if err = x.send(proxy, w, r); err == nil {
			return nil
		}
		x.free()
		reason := connectFailure(err)
		if reason == "" {
			return err
		}
		balancer.ConnectFailed(x.ctx, view.App, target, reason)
		if retried || r.ContentLength != 0 {
			return err
		}
		other, pickErr := balancer.PickOther(x.ctx, view.App, target)
		if errors.Is(pickErr, upstream.ErrBusy) {
			return pickErr
		}
		if pickErr != nil {
			return err // 다른 곳이 없으면 첫 실패로 답한다
		}
		target = other
	}
}

// fail 은 응답을 시작하지 못한 요청에 답한다. 클라이언트 잘못, 떠난 클라이언트, 서비스 장애를 이 순서로 가린다.
func (x *exchange) fail(w http.ResponseWriter, r *http.Request, err error, log *slog.Logger) {
	if status := x.clientFault(r); status != 0 {
		if status == http.StatusBadRequest {
			request.From(r).ClientLeft = clientLeft(x.body.err)
		}
		refuse(w, status)
		return
	}
	abortIfClientLeft(r)
	if x.body.unfinished() {
		w.Header().Set("Connection", "close")
	}
	status := http.StatusBadGateway
	switch {
	case errors.Is(err, upstream.ErrNoHealthyInstance), errors.Is(err, upstream.ErrBusy):
		status = http.StatusServiceUnavailable
	case errors.Is(err, errUpstreamTimeout):
		status = http.StatusGatewayTimeout
	}
	// 상한에 닿은 것은 Balancer 가 남긴다. 인스턴스가 없거나 Eureka 조회가 실패한 것은 메트릭과 PollInstances 의 로그에 있다.
	if request.From(r).Target != "" && !errors.Is(err, upstream.ErrBusy) {
		x.logFailure(log, r, status, err)
	}
	respond.JSON(w, status, respond.Error{Message: http.StatusText(status)})
}

func newProxy() *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite:        rewrite,
		Transport:      newTransport(),
		FlushInterval:  -1,                                        // 받은 조각을 바로 보낸다
		ErrorLog:       slog.NewLogLogger(slog.DiscardHandler, 0), // 실패는 앱과 인스턴스를 붙여 forward 가 남긴다
		ModifyResponse: func(res *http.Response) error { return exchangeOf(res.Request).startResponse(res) },
		// 답하지 않고 넘긴다. forward 가 다른 인스턴스로 다시 보낼 수 있다.
		ErrorHandler: func(_ http.ResponseWriter, r *http.Request, err error) { exchangeOf(r).err = err },
	}
}

func newTransport() *http.Transport {
	return &http.Transport{
		// Proxy 를 비워 HTTP_PROXY 를 따르지 않는다. ResponseHeaderTimeout 대신 exchange 가 멈춘 시간을 잰다.
		DialContext:         trackDial(dialUpstream),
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
	if traceparent := tracing.Traceparent(pr.In.Context()); traceparent != "" {
		out.Header.Set("Traceparent", traceparent)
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
