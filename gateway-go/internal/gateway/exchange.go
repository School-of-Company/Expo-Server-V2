package gateway

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"gateway-go/internal/request"
)

const (
	// upstreamTimeout 동안 서비스와 주고받은 바이트가 없으면 포기한다. 클라이언트 본문을 다 받은 뒤부터 잰다. 전체 시간이 아니라
	// 멈춘 시간이므로 계속 보내는 다운로드와 SSE 는 끊지 않는다.
	upstreamTimeout = 60 * time.Second
	// requestTimeout 안에 클라이언트가 요청을 다 보내지 못하면 408 로 끊는다. Node 의 기본값과 같다.
	requestTimeout = 300 * time.Second
	// lingerTime 은 답을 보낸 뒤 남은 업로드를 받아 버리는 시간이다. 바로 닫으면 아직 보내던 클라이언트가 답을 읽지 못할 수 있다.
	lingerTime = time.Second
)

var (
	errUpstreamTimeout = errors.New("idle timeout")
	errClientStalled   = errors.New("client stopped reading")
	errRequestTimeout  = errors.New("request timeout")
	errUpstreamClosed  = errors.New("upstream connection closed")
)

type exchangeKey struct{}

// exchange 는 클라이언트 요청 하나를 서비스로 보내는 동안의 상태다. 제한 시간, 자리, 본문을 한곳에서 정리한다.
type exchange struct {
	// ctx 는 클라이언트가 떠나거나 제한 시간이 지나면 끝난다. 이유는 context.Cause 에 있다.
	ctx    context.Context
	cancel context.CancelCauseFunc
	client *http.ResponseController
	*observer

	// 아래는 핸들러 고루틴만 쓴다.
	err     error // 응답 헤더를 받기 전의 실패
	bodyErr error // 응답 본문을 읽다 난 실패
	body    *clientBody
	// connected 는 서비스와의 연결을 얻으면 불린다.
	connected func()
	startedAt time.Time  // 첫 인스턴스를 고른 때
	status    int        // 서비스가 답한 상태 코드. 0 이면 답을 받지 못했다
	conn      net.Conn   // 지금 시도가 얻은 연결. 없으면 nil
	span      trace.Span // 지금 시도

	mu         sync.Mutex
	release    func()      // 잡은 자리를 돌려준다. 없으면 nil
	idle       *time.Timer // 클라이언트 본문을 다 받기 전에는 nil
	lastActive time.Time
	sent       bool // 서비스에 한 바이트라도 보냈을 수 있다
	answered   bool // 서비스에서 한 바이트라도 받았다
	responding bool // 클라이언트에 응답을 시작했다
	reading    bool // 서비스의 응답 본문을 기다린다. 응답을 시작한 뒤 거짓이면 클라이언트에 쓰는 중이다
	done       bool
	dialing    addresses // 아직 열리지 않은 연결의 주소
}

func exchangeOf(r *http.Request) *exchange { return r.Context().Value(exchangeKey{}).(*exchange) }

func newExchange(w http.ResponseWriter, r *http.Request, observer *observer) *exchange {
	x := &exchange{client: http.NewResponseController(w), observer: observer}
	ctx, cancel := context.WithCancelCause(r.Context())
	x.cancel = cancel
	x.ctx = httptrace.WithClientTrace(context.WithValue(ctx, exchangeKey{}, x), &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			if conn, ok := info.Conn.(*upstreamConn); ok {
				conn.owner.Store(x)
				x.conn = conn
				x.body.start(x)
				x.connected()
			}
		},
	})
	context.AfterFunc(ctx, func() {
		x.mu.Lock()
		defer x.mu.Unlock()
		if x.responding && !x.done {
			// 받지 않는 클라이언트에 쓰느라 멈춰 있으면 취소를 알아채지 못한다.
			_ = x.client.SetWriteDeadline(time.Now())
		}
	})
	return x
}

// send 는 요청을 한 번 보내고 응답을 끝까지 전달한다. 응답을 시작하기 전에 실패하면 오류를 돌려주고 w 에는 아무것도 쓰지 않는다.
// 시작한 뒤에 실패하면 http.ErrAbortHandler 로 panic 한다.
func (x *exchange) send(proxy http.Handler, w http.ResponseWriter, r *http.Request) error {
	if x.body == nil {
		x.watchIdle()
	}
	x.err, x.conn = nil, nil
	ctx, span := x.Tracer.Client(x.ctx, spanMethod(r.Method))
	x.span = span
	defer x.endSpan(r)
	proxy.ServeHTTP(w, r.WithContext(ctx))
	return x.err
}

// endSpan 은 서비스로 보낸 시도 하나의 span 을 끝낸다. 서비스는 이 span 의 아래에 붙는다.
func (x *exchange) endSpan(r *http.Request) {
	if x.span.IsRecording() {
		view, upstream := request.From(r), x.upstreamAddresses()
		host, port := splitAddress(view.Target)
		x.span.SetAttributes(append(methodAttributes(r.Method),
			attribute.String("url.full", "http://"+view.Target+view.Path),
			attribute.String("server.address", host),
			attribute.Int("server.port", port),
		)...)
		if upstream.RemoteAddress != "" {
			x.span.SetAttributes(attribute.String("network.peer.address", upstream.RemoteAddress), attribute.Int("network.peer.port", upstream.RemotePort))
		}
		if x.status != 0 {
			x.span.SetAttributes(attribute.Int("http.response.status_code", x.status))
		}
		err := x.err
		if err == nil {
			err = x.failure(r) // 응답을 받다 떠난 클라이언트는 오류가 아니다. SSE 는 늘 그렇게 끝난다
		}
		if err != nil {
			failSpan(x.span, errorCode(err), errorCode(err))
		} else if x.status >= 400 {
			failSpan(x.span, strconv.Itoa(x.status), "")
		}
	}
	x.span.End()
}

// upstreamAddresses 는 지금 시도가 쓴 연결의 주소다. 연결을 열지 못했으면 비어 있다. 답이 없는 연결 시도는 로컬 포트까지 안다.
func (x *exchange) upstreamAddresses() addresses {
	if x.conn != nil {
		return addressesOf(x.conn.LocalAddr(), x.conn.RemoteAddr().String())
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.dialing
}

// hold 는 자리를 맡는다. release 는 서비스와의 일이 끝나는 때 한 번만 불린다.
func (x *exchange) hold(connected, release func()) {
	x.connected = connected
	x.mu.Lock()
	defer x.mu.Unlock()
	x.dialing = addresses{}
	x.release = release
}

func (x *exchange) free() {
	x.mu.Lock()
	release := x.release
	x.release = nil
	x.mu.Unlock()
	if release != nil {
		release()
	}
}

// watchIdle 은 upstreamTimeout 을 재기 시작한다. 여러 번 불러도 된다.
func (x *exchange) watchIdle() {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.idle == nil && !x.done {
		x.lastActive = time.Now()
		x.idle = time.AfterFunc(upstreamTimeout, x.checkIdle)
	}
}

func (x *exchange) checkIdle() {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.done {
		return
	}
	if rest := upstreamTimeout - time.Since(x.lastActive); rest > 0 {
		x.idle.Reset(rest)
		return
	}
	if x.responding && !x.reading {
		x.cancel(errClientStalled)
		return
	}
	x.cancel(errUpstreamTimeout)
}

// wait 는 서비스의 응답 본문을 기다리기 시작하거나 끝낼 때 부른다. 클라이언트에 쓰느라 보낸 시간을 서비스가 멈춘 시간에 더하지 않는다.
func (x *exchange) wait(reading bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.reading, x.lastActive = reading, time.Now()
}

// startResponse 는 응답 헤더를 받은 뒤, 클라이언트에 쓰기 전에 부른다.
func (x *exchange) startResponse(res *http.Response) error {
	x.mu.Lock()
	x.responding = x.ctx.Err() == nil
	responding := x.responding
	x.mu.Unlock()
	x.Metrics.Upstream(request.From(res.Request).App, time.Since(x.startedAt))
	if !responding {
		return context.Cause(x.ctx) // 아직 504 로 답할 수 있다
	}
	x.status = res.StatusCode
	if x.body.unfinished() {
		res.Header.Set("Connection", "close") // 남은 본문을 다 받지 않을 것이므로 연결을 다시 쓸 수 없다
	}
	res.Body = &upstreamBody{res.Body, x}
	return nil
}

// endUpstream 은 응답을 다 받았을 때 부른다. 남은 일은 마지막 조각을 클라이언트에 보내는 것뿐이라 자리를 돌려주고 쓰기 기한만 둔다.
func (x *exchange) endUpstream() {
	x.stopIdle()
	if x.ctx.Err() == nil { // 이미 취소됐으면 쓰기를 바로 끝내게 둔다
		limitWrite(x.client)
	}
	x.free()
}

func (x *exchange) stopIdle() {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.done = true
	if x.idle != nil {
		x.idle.Stop()
	}
}

// finish 는 핸들러가 끝날 때 반드시 부른다. answered 는 응답을 끝까지 보냈다는 뜻이고, 거짓이면 연결을 바로 닫는다.
func (x *exchange) finish(answered bool) {
	x.stopIdle()
	x.free()
	x.cancel(nil)
	if !x.body.unfinished() {
		return
	}
	// net/http 는 핸들러가 끝나면 남은 본문을 제한 시간 없이 읽는다. 멈춘 업로드가 연결과 고루틴을 붙잡지 않게 기한을 둔다.
	// 읽던 것을 먼저 멈춰야 한다. net/http 가 읽는 중인 연결의 기한은 지우기 때문이다.
	_ = x.body.reader.Close()
	_ = x.client.SetReadDeadline(time.Now())
	<-x.body.ended
	if answered {
		_ = x.client.SetReadDeadline(time.Now().Add(lingerTime))
	}
}

// clientFault 는 클라이언트 때문에 실패했을 때 답할 상태 코드다. 0 이면 클라이언트 잘못이 아니다. 업로드 중에 떠난 클라이언트도 400 이다.
// 쓰는 쪽만 닫은 클라이언트와 구별할 수 없고, 떠났다면 답은 버려진다.
func (x *exchange) clientFault(r *http.Request) int {
	if context.Cause(x.ctx) == errRequestTimeout {
		return http.StatusRequestTimeout
	}
	if x.body == nil || !x.body.started {
		return 0
	}
	if r.Context().Err() != nil {
		// 본문을 읽다 실패하면 net/http 가 ctx 를 먼저 끝낸다. 읽던 고루틴이 이유를 적을 때까지 기다린다.
		_ = x.body.reader.Close()
		<-x.body.ended
	}
	select {
	case <-x.body.ended:
		return badBodyStatus(x.body.err)
	default:
		return 0
	}
}

// badBodyStatus 는 요청 본문을 읽다 난 오류의 상태 코드다. 오류가 없으면 0 이다.
func badBodyStatus(err error) int {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, os.ErrDeadlineExceeded):
		return http.StatusRequestTimeout
	}
	return http.StatusBadRequest
}

// clientLeft 는 요청 본문이 클라이언트가 연결을 닫아서 끝났는지 알린다. 거짓이면 본문의 형식이 틀렸다.
func clientLeft(err error) bool {
	if _, ok := errors.AsType[*net.OpError](err); ok {
		return !errors.Is(err, os.ErrDeadlineExceeded)
	}
	return errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe)
}

// clientBody 는 따로 읽는 클라이언트 본문이다. net/http 의 본문은 읽는 동안 닫을 수 없어서, Transport 에 그대로 주면 업로드가 멈춘
// 동안 서비스의 실패와 응답의 끝이 전해지지 않는다. 사이에 파이프를 두면 읽기를 기다리지 않고 닫을 수 있다.
type clientBody struct {
	src     io.Reader
	reader  *io.PipeReader
	writer  *io.PipeWriter
	started bool          // 핸들러 고루틴만 쓴다
	ended   chan struct{} // 읽는 고루틴이 끝나면 닫힌다. 아래 둘은 그 뒤에만 읽는다
	eof     bool
	err     error // 클라이언트에서 읽다 난 오류
}

// stream 은 src 를 읽을 준비를 하고 Transport 에 줄 본문을 돌려준다.
func (x *exchange) stream(src io.Reader) io.ReadCloser {
	x.body = &clientBody{src: src, ended: make(chan struct{})}
	x.body.reader, x.body.writer = io.Pipe()
	return x.body.reader
}

// start 는 서비스와의 연결을 얻은 뒤에 읽기를 시작한다. ReverseProxy 가 요청을 복사하기 전에 읽으면 트레일러를 함께 건드린다.
// 연결하지 못하면 읽지 않고, 남은 본문은 net/http 가 처리한다.
func (b *clientBody) start(x *exchange) {
	if b == nil || b.started {
		return
	}
	b.started = true
	go func() {
		// 서비스가 본문을 읽지 않아 파이프에서 멈춘 동안에는 http.Server 의 ReadTimeout 이 걸리지 않는다.
		limit := time.AfterFunc(requestTimeout, func() { x.cancel(errRequestTimeout) })
		b.eof, b.err = b.copy()
		limit.Stop()
		x.watchIdle()  // 서비스가 본문을 더 받지 않아 끝났어도 잰다. 이제 기다릴 것은 서비스뿐이다
		close(b.ended) // 실패를 알리기 전에 닫는다. clientFault 가 이유를 볼 수 있어야 한다
		b.writer.CloseWithError(b.err)
	}()
}

// copy 는 본문을 파이프로 옮긴다. 서비스가 더 받지 않아서 멈추면 eof 는 거짓이고 err 는 nil 이다.
func (b *clientBody) copy() (eof bool, err error) {
	buf := make([]byte, 32<<10)
	for {
		n, err := b.src.Read(buf)
		if n > 0 {
			if _, err := b.writer.Write(buf[:n]); err != nil {
				return false, nil
			}
		}
		if err == io.EOF {
			return true, nil
		}
		if err != nil {
			return false, err
		}
	}
}

// unfinished 는 읽기 시작한 본문이 남았는지 알린다.
func (b *clientBody) unfinished() bool {
	if b == nil || !b.started {
		return false
	}
	select {
	case <-b.ended:
		return !b.eof
	default:
		return true
	}
}

// upstreamBody 는 서비스의 응답 본문이다.
type upstreamBody struct {
	io.ReadCloser
	x *exchange
}

func (b *upstreamBody) Read(p []byte) (int, error) {
	b.x.wait(true)
	n, err := b.ReadCloser.Read(p)
	b.x.wait(false)
	if err == io.EOF {
		b.x.endUpstream()
	} else if err != nil {
		b.x.bodyErr = err
	}
	return n, err
}

// upstreamConn 은 서비스와의 연결 하나다. 지금 이 연결을 쓰는 exchange 에 일어난 일을 알린다.
type upstreamConn struct {
	net.Conn
	owner atomic.Pointer[exchange]

	mu    sync.Mutex
	ended bool // 읽기가 실패했다. 서비스가 연결을 닫았다
}

func (c *upstreamConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if err != nil {
		c.mu.Lock()
		c.ended = true
		c.mu.Unlock()
	}
	if x := c.owner.Load(); x != nil {
		x.received(n, err)
	}
	return n, err
}

func (c *upstreamConn) Write(p []byte) (int, error) {
	x := c.owner.Load()
	c.mu.Lock()
	if c.ended {
		// Transport 는 닫힌 연결의 요청을 새 연결로 다시 보낸다. 여기서 한 바이트라도 쓰면 두 번 전달될 수 있다.
		c.mu.Unlock()
		return 0, errUpstreamClosed
	}
	if x != nil {
		x.sending()
	}
	c.mu.Unlock()
	n, err := c.Conn.Write(p)
	if x != nil && n > 0 {
		x.active()
	}
	return n, err
}

func (c *upstreamConn) Close() error {
	err := c.Conn.Close()
	if x := c.owner.Load(); x != nil && x.body != nil {
		x.body.writer.CloseWithError(errUpstreamClosed)
	}
	return err
}

func (x *exchange) active() {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.lastActive = time.Now()
}

// sending 은 쓰기 전에 부른다. 쓴 뒤에 표시하면 그 사이에 온 연결 종료를 "보내기 전"으로 잘못 본다.
func (x *exchange) sending() {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.sent = true
}

func (x *exchange) received(n int, err error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if n > 0 {
		x.lastActive, x.answered = time.Now(), true
	}
	if err != nil && x.sent && !x.answered {
		// Transport 는 재사용한 연결이 답 없이 끊기면 GET 이나 Idempotency-Key 가 있는 요청을 스스로 다시 보낸다. 요청이 이미
		// 처리됐을 수 있고, 남은 연결 수만큼 되풀이될 수도 있다. Transport 가 이 오류를 보기 전에 취소해 막는다.
		x.cancel(fmt.Errorf("%w before a response: %w", errUpstreamClosed, err))
	}
}

type dialFunc = func(ctx context.Context, network, addr string) (net.Conn, error)

// trackDial 은 연결을 upstreamConn 으로 감싼다. Transport 는 요청이 취소돼도 연결 시도를 계속하므로 여기서 함께 취소한다.
// 그대로 두면 떠난 요청의 연결 시도가 연결 수를 차지해 다른 요청이 기다린다.
func trackDial(dial dialFunc) dialFunc {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if x, ok := ctx.Value(exchangeKey{}).(*exchange); ok {
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(ctx)
			defer cancel()
			defer context.AfterFunc(x.ctx, cancel)()
		}
		conn, err := dial(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return &upstreamConn{Conn: conn}, nil
	}
}

// synWait 은 답이 없는 연결 시도의 로컬 주소를 읽는 때다. 제한 시간이 지나면 소켓이 닫혀 읽을 수 없다.
const synWait = upstreamConnectTimeout - 100*time.Millisecond

// dialUpstream 은 upstreamConnectTimeout 안에 연결한다. 답이 없으면 exchange 에 로컬 주소를 남겨 패킷 기록에서 SYN 을 찾을 수 있게 한다.
func dialUpstream(ctx context.Context, network, addr string) (net.Conn, error) {
	x, _ := ctx.Value(exchangeKey{}).(*exchange)
	var timer *time.Timer
	dialer := net.Dialer{Timeout: upstreamConnectTimeout, Control: func(_, _ string, socket syscall.RawConn) error {
		if x != nil {
			timer = time.AfterFunc(synWait, func() {
				if local := localAddress(socket); local != nil {
					x.mu.Lock()
					defer x.mu.Unlock()
					x.dialing = addressesOf(local, addr)
				}
			})
		}
		return nil
	}}
	conn, err := dialer.DialContext(ctx, network, addr)
	if timer != nil {
		timer.Stop()
	}
	return conn, err
}

// localAddress 는 이미 닫힌 소켓이면 nil 을 돌려준다.
func localAddress(socket syscall.RawConn) (local net.Addr) {
	_ = socket.Control(func(fd uintptr) {
		switch addr, _ := syscall.Getsockname(int(fd)); addr := addr.(type) {
		case *syscall.SockaddrInet4:
			local = &net.TCPAddr{IP: addr.Addr[:], Port: addr.Port}
		case *syscall.SockaddrInet6:
			local = &net.TCPAddr{IP: addr.Addr[:], Port: addr.Port}
		}
	})
	return local
}

// connectFailure 는 서비스에 연결하지 못한 이유다. 연결한 뒤의 실패나 게이트웨이 자신의 문제(파일 수 한도 등)면 빈 문자열이다.
// 연결하지 못했으면 요청이 한 바이트도 가지 않았으므로 다른 인스턴스로 다시 보내도 안전하다.
func connectFailure(err error) string {
	dial, ok := errors.AsType[*net.OpError](err)
	switch {
	case !ok || dial.Op != "dial":
		return ""
	case dial.Timeout():
		return "timeout"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "refused"
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTDOWN), errors.Is(err, syscall.ENETDOWN):
		return "unreachable"
	}
	return ""
}

// failure 는 응답을 시작한 뒤 서비스 때문에 끊긴 이유다. 클라이언트가 떠났거나, 응답을 받아 가지 않았거나,
// 본문을 잘못 보낸 것이면 nil 이다.
func (x *exchange) failure(r *http.Request) error {
	switch cause := context.Cause(x.ctx); cause {
	case errUpstreamTimeout:
		return cause
	case errClientStalled:
		return nil
	}
	if r.Context().Err() != nil || x.clientFault(r) != 0 {
		return nil
	}
	return cmp.Or(x.bodyErr, context.Cause(x.ctx))
}
