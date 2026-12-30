package gateway

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"gateway-go/internal/config"
	"gateway-go/internal/eureka"
	"gateway-go/internal/metrics"
	"gateway-go/internal/upstream"
)

// 이 파일의 테스트는 메모리 안의 네트워크(net.Pipe)를 쓴다. 그래야 synctest 의 가짜 시계로 제한 시간을 기다리지 않는다.

const (
	app            = "app"
	gatewayTimeout = `{"message":"Gateway Timeout"}`
	// settle 은 net/http 가 연결을 닫기 전에 쉬는 시간보다 길다. 가짜 시계라 실제로 기다리지 않는다.
	settle = 5 * time.Second
)

type pipeListener struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newPipeListener() *pipeListener {
	return &pipeListener{conns: make(chan net.Conn), closed: make(chan struct{})}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.conns:
		return conn, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}
func (l *pipeListener) Close() error   { l.once.Do(func() { close(l.closed) }); return nil }
func (l *pipeListener) Addr() net.Addr { return &net.TCPAddr{} }

func (l *pipeListener) dial(context.Context) (net.Conn, error) {
	client, server := net.Pipe()
	select {
	case l.conns <- server:
		return client, nil
	case <-l.closed:
		return nil, dialError(syscall.ECONNREFUSED)
	}
}

func dialError(err error) error {
	return &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", err)}
}

// host 는 인스턴스 하나다. 연결을 받는 방법만 정한다.
type host func(ctx context.Context) (net.Conn, error)

func refused(context.Context) (net.Conn, error) { return nil, dialError(syscall.ECONNREFUSED) }

// blackhole 은 SYN 에 답하지 않는 호스트다. net.Dialer 의 제한 시간을 흉내 낸다.
func blackhole(ctx context.Context) (net.Conn, error) {
	select {
	case <-time.After(upstreamConnectTimeout):
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded}
	case <-ctx.Done():
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("operation was canceled")}
	}
}

func service(t *testing.T, handle http.HandlerFunc) host {
	listener := newPipeListener()
	server := &http.Server{Handler: handle, ErrorLog: slog.NewLogLogger(slog.DiscardHandler, 0)}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { server.Close(); time.Sleep(settle) })
	return listener.dial
}

type fixture struct {
	t        *testing.T
	hosts    int
	listener *pipeListener
	server   *http.Server
	balancer *upstream.Balancer
	log      *syncBuffer
	stop     chan struct{} // 닫으면 종료 신호를 받은 것과 같다
	stopped  chan struct{} // Serve 가 끝나면 닫힌다
}

// newFixture 는 실제 서버 설정과 프록시를 메모리 네트워크에 띄운다. 인스턴스는 10.0.0.1:1, 10.0.0.2:2 순서다.
func newFixture(t *testing.T, hosts ...host) *fixture {
	log := &syncBuffer{}
	return newObservedFixture(t, log, slog.New(slog.NewTextHandler(log, nil)), Telemetry{Metrics: metrics.New()}, hosts...)
}

func newObservedFixture(t *testing.T, log *syncBuffer, logger *slog.Logger, telemetry Telemetry, hosts ...host) *fixture {
	var list []eureka.Instance
	byAddr := map[string]host{}
	for i, h := range hosts {
		instance := eureka.Instance{IPAddr: "10.0.0." + strconv.Itoa(i+1), Port: i + 1, Status: "UP"}
		list = append(list, instance)
		byAddr[net.JoinHostPort(instance.IPAddr, strconv.Itoa(instance.Port))] = h
	}
	policy := config.Upstream{AllowedPorts: config.PortRange{Min: 1, Max: 65535}}
	balancer := upstream.NewBalancer(func(context.Context, string) ([]eureka.Instance, error) { return list, nil }, policy, logger, telemetry.Metrics)
	proxy, observer := newProxy(), &observer{telemetry, logger, nil}
	transport := proxy.Transport.(*http.Transport)
	transport.DialContext = trackDial(func(ctx context.Context, _, addr string) (net.Conn, error) { return byAddr[addr](ctx) })
	f := &fixture{t: t, hosts: len(hosts), listener: newPipeListener(), balancer: balancer, log: log, stop: make(chan struct{}), stopped: make(chan struct{})}
	f.server = NewServer(enter(map[string]string{"/": app}, observer, ready(forward(balancer, proxy, logger, observer))), logger)
	go func() { _ = Serve(f.server, f.listener, f.stop, logger); close(f.stopped) }()
	t.Cleanup(func() { f.server.Close(); transport.CloseIdleConnections(); time.Sleep(settle) })
	return f
}

func (f *fixture) dial() (net.Conn, *bufio.Reader) {
	f.t.Helper()
	conn, err := f.listener.dial(f.t.Context())
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { conn.Close() })
	return conn, bufio.NewReader(conn)
}

// ask 는 새 연결로 요청 하나를 보내고 답을 끝까지 읽는다.
func (f *fixture) ask(raw string) (int, string, error) {
	f.t.Helper()
	conn, reader := f.dial()
	defer conn.Close()
	go func() { _, _ = io.WriteString(conn, raw) }()
	return read(reader)
}

func read(reader *bufio.Reader) (int, string, error) {
	res, err := http.ReadResponse(reader, nil)
	if err != nil {
		return 0, "", err
	}
	body, err := io.ReadAll(res.Body)
	return res.StatusCode, string(body), err
}

func (f *fixture) want(name string, status int, body string) func(int, string, error) {
	return func(gotStatus int, gotBody string, err error) {
		f.t.Helper()
		if gotStatus != status || gotBody != body || err != nil {
			f.t.Errorf("%s: %d %q %v, want %d %q", name, gotStatus, gotBody, err, status, body)
		}
	}
}

// wantFree 는 모든 자리가 돌아왔는지 본다. 자리가 하나라도 새면 MaxInFlight 번 잡을 수 없다.
func (f *fixture) wantFree() {
	f.t.Helper()
	synctest.Wait()
	for i := range f.hosts { // 격리된 인스턴스의 자리도 센다
		f.balancer.Connected(app, fmt.Sprintf("10.0.0.%d:%d", i+1, i+1))
	}
	target, err := f.balancer.Pick(f.t.Context(), app)
	if err != nil {
		f.t.Fatal(err)
	}
	got := map[string]int{target: 1}
	for {
		if target, err = f.balancer.Pick(f.t.Context(), app); err != nil {
			break
		}
		got[target]++
	}
	for target, n := range got {
		if n != upstream.MaxInFlight {
			f.t.Errorf("%s 에 돌아오지 않은 자리 %d개", target, upstream.MaxInFlight-n)
		}
		for range n {
			f.balancer.Release(target)
		}
	}
}

func elapsed(start time.Time) time.Duration { return time.Since(start).Round(time.Millisecond) }

const (
	get  = "GET /x HTTP/1.1\r\nHost: a\r\n\r\n"
	post = "POST /x HTTP/1.1\r\nHost: a\r\nContent-Length: 2\r\n\r\nhi"
	big  = 100_000
)

var bigHead = "POST /x HTTP/1.1\r\nHost: a\r\nContent-Length: " + strconv.Itoa(big) + "\r\n\r\n"

// begin 은 작은 조각을 먼저 보낸다. ReverseProxy 는 첫 쓰기와 함께 flush 고루틴을 띄우는데, 그 쓰기가 막히면 고루틴이 뮤텍스에서
// 기다리고 synctest 의 시계가 멈춘다.
func begin(w http.ResponseWriter) {
	_, _ = io.WriteString(w, "x")
	_ = http.NewResponseController(w).Flush()
	time.Sleep(time.Millisecond)
}

func hang(_ http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)
	<-r.Context().Done()
}

func ok(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)
	_, _ = io.WriteString(w, "ok")
}

// ---- proxy-timeout.e2e-spec.ts ----

func TestSilentUpstreamIs504(t *testing.T) {
	for name, raw := range map[string]string{"GET": get, "POST": post, "큰 본문": bigHead + strings.Repeat("x", big), "Expect": strings.Replace(post, "\r\n\r\n", "\r\nExpect: 100-continue\r\n\r\n", 1)} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				hits, closed := 0, make(chan struct{})
				up := service(t, func(w http.ResponseWriter, r *http.Request) { hits++; hang(w, r); close(closed) })
				f := newFixture(t, up)
				start := time.Now()
				conn, reader := f.dial()
				go func() { _, _ = io.WriteString(conn, raw) }()
				if name == "Expect" {
					_, _ = reader.Discard(len("HTTP/1.1 100 Continue\r\n\r\n"))
				}
				f.want(name, 504, gatewayTimeout)(read(reader))
				if elapsed(start) != upstreamTimeout {
					t.Errorf("%v 뒤에 답했다", elapsed(start))
				}
				<-closed
				if hits != 1 {
					t.Errorf("%d번 보냈다. 시간 초과는 다시 보내지 않는다", hits)
				}
				if got := strings.Count(f.log.String(), "level=ERROR"); got != 1 || !strings.Contains(f.log.String(), "status=504") {
					t.Errorf("로그: %s", f.log)
				}
				f.wantFree()
			})
		})
	}
}

func TestStallInResponseClosesBothConnections(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		closed := make(chan struct{})
		f := newFixture(t, service(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "partial")
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
			close(closed)
		}))
		start := time.Now()
		if status, body, err := f.ask(get); status != 200 || body != "partial" || err == nil {
			t.Errorf("%d %q %v, want 잘린 200", status, body, err)
		}
		if elapsed(start) != upstreamTimeout {
			t.Errorf("%v 뒤에 닫혔다", elapsed(start))
		}
		<-closed
		if got := strings.Count(f.log.String(), "\n"); got != 1 {
			t.Errorf("로그 %d줄, want 1줄: %s", got, f.log)
		}
		f.wantFree()
	})
}

// 읽지 않는 클라이언트가 자리를 계속 차지하면 안 된다.
func TestClientThatStopsReadingIsClosed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, service(t, func(w http.ResponseWriter, r *http.Request) {
			begin(w)
			for r.Context().Err() == nil {
				if _, err := w.Write(make([]byte, 64<<10)); err != nil {
					return
				}
			}
		}))
		conn, reader := f.dial()
		_, _ = io.WriteString(conn, get)
		if _, err := http.ReadResponse(reader, nil); err != nil { // 헤더만 읽고 멈춘다
			t.Fatal(err)
		}
		_, _ = reader.ReadByte()
		time.Sleep(upstreamTimeout + time.Second)
		if f.log.String() != "" {
			t.Errorf("클라이언트가 멈춘 것을 서비스 장애로 남겼다: %s", f.log)
		}
		f.wantFree()
	})
}

// 서비스가 응답을 다 보냈거나 게이트웨이가 직접 답할 때도 받지 않는 클라이언트를 끊는다.
func TestClientThatNeverReadsShortAnswerIsClosed(t *testing.T) {
	for name, raw := range map[string]string{"서비스 응답": get, "게이트웨이 응답": "GET /ready HTTP/1.1\r\nHost: a\r\n\r\n"} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFixture(t, service(t, func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Length", "3001") // 게이트웨이가 마지막 조각과 함께 끝을 안다
					begin(w)
					_, _ = w.Write(make([]byte, 3000))
				}))
				conn, reader := f.dial()
				_, _ = io.WriteString(conn, raw)
				if name == "서비스 응답" { // begin 의 조각까지만 읽는다
					if _, err := http.ReadResponse(reader, nil); err != nil {
						t.Fatal(err)
					}
					_, _ = reader.ReadByte()
				}
				time.Sleep(upstreamTimeout + time.Second)
				if rest, _ := io.ReadAll(reader); len(rest) != 0 {
					t.Errorf("61초 뒤에도 연결이 열려 있어 %d바이트를 받았다", len(rest))
				}
				if f.log.String() != "" {
					t.Errorf("로그: %s", f.log)
				}
				f.wantFree()
			})
		})
	}
}

// 앞 응답의 쓰기 기한이 남아 같은 연결의 다음 응답을 끊으면 안 된다.
func TestNextResponseOnConnectionIsNotCut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const events = 5
		f := newFixture(t, service(t, func(w http.ResponseWriter, r *http.Request) {
			for range events {
				_, _ = io.WriteString(w, "x")
				_ = http.NewResponseController(w).Flush()
				time.Sleep(upstreamTimeout / 2)
			}
		}))
		conn, reader := f.dial()
		for range 2 {
			_, _ = io.WriteString(conn, get)
			f.want("이어진 요청", 200, strings.Repeat("x", events))(read(reader))
		}
	})
}

// 클라이언트가 멈춘 시간을 서비스가 멈춘 시간에 더하지 않는다.
func TestClientPauseDoesNotCountAgainstUpstream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, service(t, func(w http.ResponseWriter, r *http.Request) {
			begin(w)
			_, _ = w.Write(make([]byte, 3000))
			_ = http.NewResponseController(w).Flush()
			time.Sleep(upstreamTimeout + 20*time.Second)
			_, _ = io.WriteString(w, "end")
		}))
		conn, reader := f.dial()
		_, _ = io.WriteString(conn, get)
		res, err := http.ReadResponse(reader, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = res.Body.Read(make([]byte, 1))
		time.Sleep(upstreamTimeout - 10*time.Second)
		if body, err := io.ReadAll(res.Body); len(body) != 3003 || err != nil {
			t.Errorf("%d바이트, %v", len(body), err)
		}
	})
}

// 격리가 끝난 뒤 본문 있는 요청이 죽은 인스턴스로 몰리지 않는다.
func TestQuarantineEndDoesNotFailManyRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dials := 0
		f := newFixture(t, func(ctx context.Context) (net.Conn, error) { dials++; return blackhole(ctx) }, service(t, ok))
		f.want("격리 시작", 200, "ok")(f.ask(get))
		time.Sleep(11 * time.Second)
		dials = 0
		var mu sync.Mutex
		failed := 0
		var wg sync.WaitGroup
		for range 100 {
			wg.Go(func() {
				if status, _, _ := f.ask(post); status != 200 {
					mu.Lock()
					failed++
					mu.Unlock()
				}
			})
			time.Sleep(10 * time.Millisecond)
		}
		wg.Wait()
		if failed != 1 || dials != 1 {
			t.Errorf("%d개 실패, 연결 시도 %d번, want 1과 1", failed, dials)
		}
	})
}

func TestStreamThatKeepsSendingIsNeverCut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const events = 20
		f := newFixture(t, service(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			for range events {
				_, _ = io.WriteString(w, "x")
				_ = http.NewResponseController(w).Flush()
				time.Sleep(upstreamTimeout - time.Second)
			}
		}))
		// 전체 시간은 요청을 받는 제한 시간(300초)보다도 길다.
		for name, raw := range map[string]string{"GET": get, "POST": post, "큰 본문": bigHead + strings.Repeat("x", big)} {
			f.want(name, 200, strings.Repeat("x", events))(f.ask(raw))
		}
		f.wantFree()
	})
}

func TestSlowUploadIsNotAnUpstreamTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, service(t, ok))
		conn, reader := f.dial()
		go func() {
			_, _ = io.WriteString(conn, bigHead+strings.Repeat("x", big/2))
			time.Sleep(2 * upstreamTimeout)
			_, _ = io.WriteString(conn, strings.Repeat("x", big/2))
		}()
		f.want("느린 업로드", 200, "ok")(read(reader))
	})
}

// Node 의 requestTimeout 과 같이 300초 안에 요청을 다 받지 못하면 408 로 끊는다.
func TestRequestReceiveTimeout(t *testing.T) {
	stopReading := func(http.ResponseWriter, *http.Request) { time.Sleep(requestTimeout + time.Second) }
	for name, tc := range map[string]struct {
		raw    string
		handle http.HandlerFunc
	}{
		"작은 본문":   {strings.TrimSuffix(post, "i"), ok},
		"큰 본문":    {bigHead + "x", ok},
		"chunked": {"POST /x HTTP/1.1\r\nHost: a\r\nTransfer-Encoding: chunked\r\n\r\n1\r\nx\r\n", ok},
		"서비스가 본문을 읽지 않는 업로드": {bigHead + strings.Repeat("x", big-1), stopReading},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFixture(t, service(t, tc.handle))
				start := time.Now()
				f.want(name, 408, "")(f.ask(tc.raw))
				if elapsed(start) != requestTimeout {
					t.Errorf("%v 뒤에 답했다", elapsed(start))
				}
				if strings.Contains(f.log.String(), "ERROR") {
					t.Errorf("클라이언트 잘못을 서비스 장애로 남겼다: %s", f.log)
				}
				time.Sleep(time.Second)
				f.wantFree()
			})
		})
	}
}

// ---- 업로드가 멈춘 동안의 서비스 장애와 이른 응답 ----

func TestUpstreamFailureDuringStalledUploadIs502AtOnce(t *testing.T) {
	for name, raw := range map[string]string{"Content-Length": bigHead + "x", "chunked": "POST /x HTTP/1.1\r\nHost: a\r\nTransfer-Encoding: chunked\r\n\r\n1\r\nx\r\n"} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFixture(t, service(t, func(w http.ResponseWriter, r *http.Request) {
					time.Sleep(time.Second)
					conn, _, _ := http.NewResponseController(w).Hijack()
					conn.Close()
				}))
				start := time.Now()
				f.want(name, 502, badGateway)(f.ask(raw))
				if elapsed(start) > 2*time.Second {
					t.Errorf("%v 뒤에 답했다", elapsed(start))
				}
				if got := strings.Count(f.log.String(), "level=ERROR"); got != 1 {
					t.Errorf("로그 %d줄: %s", got, f.log)
				}
				f.wantFree()
			})
		})
	}
}

func TestEarlyAnswerEndsWhileUploadStalls(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, service(t, func(w http.ResponseWriter, r *http.Request) {
			_ = http.NewResponseController(w).EnableFullDuplex()
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			_, _ = io.WriteString(w, "too ")
			_ = http.NewResponseController(w).Flush()
			_, _ = io.WriteString(w, "large")
		}))
		conn, reader := f.dial()
		_, _ = io.WriteString(conn, bigHead+"x")
		start := time.Now()
		res, err := http.ReadResponse(reader, nil)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		if res.StatusCode != 413 || string(body) != "too large" || err != nil || !res.Close {
			t.Errorf("%d %q %v close=%v", res.StatusCode, body, err, res.Close)
		}
		if elapsed(start) > time.Second {
			t.Errorf("응답의 끝이 %v 뒤에 왔다", elapsed(start))
		}
		if _, err := reader.ReadByte(); err != io.EOF || elapsed(start) > 3*time.Second {
			t.Errorf("연결이 %v 뒤에 %v 로 끝났다", elapsed(start), err)
		}
		f.wantFree()
	})
}

func TestClientLeavingDuringUploadIsNotAnUpstreamFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		closed := make(chan struct{})
		f := newFixture(t, service(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			close(closed)
		}))
		conn, _ := f.dial()
		_, _ = io.WriteString(conn, bigHead+"x")
		synctest.Wait()
		conn.Close()
		<-closed
		synctest.Wait()
		if f.log.String() != "" {
			t.Errorf("로그: %s", f.log)
		}
		f.wantFree()
	})
}

// ---- proxy-connect-failure.e2e-spec.ts ----

func TestConnectFailure(t *testing.T) {
	for name, tc := range map[string]struct {
		dead    host
		elapsed time.Duration
	}{"거부": {refused, 0}, "SYN 에 답이 없음": {blackhole, upstreamConnectTimeout}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				f := newFixture(t, tc.dead)
				f.want("하나뿐", 502, badGateway)(f.ask(get))
				if elapsed(start) != tc.elapsed {
					t.Errorf("%v 뒤에 답했다", elapsed(start))
				}
				f.wantFree()

				dials, hits := 0, 0
				dead := func(ctx context.Context) (net.Conn, error) { dials++; return tc.dead(ctx) }
				live := service(t, func(w http.ResponseWriter, r *http.Request) { hits++; ok(w, r) })
				f = newFixture(t, dead, live)
				for range 6 {
					f.want("다른 인스턴스로 재시도", 200, "ok")(f.ask(get))
				}
				if dials != 1 || hits != 6 {
					t.Errorf("죽은 인스턴스에 %d번, 산 인스턴스에 %d번 보냈다", dials, hits)
				}
				if strings.Contains(f.log.String(), "ERROR") {
					t.Errorf("재시도로 성공한 요청을 장애로 남겼다: %s", f.log)
				}
				f.wantFree()

				hits = 0
				f = newFixture(t, dead, live)
				f.want("본문이 있으면 재시도하지 않는다", 502, badGateway)(f.ask(post))
				if hits != 0 {
					t.Error("본문이 있는 요청을 다시 보냈다")
				}

				dials = 0
				f = newFixture(t, dead, live, dead)
				f.want("재시도는 한 번뿐", 502, badGateway)(f.ask(get))
				if dials != 2 || hits != 0 {
					t.Errorf("연결 시도 %d번, 전달 %d번", dials, hits)
				}
				f.wantFree()
			})
		})
	}
}

func TestServerErrorIsNotRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hits := 0
		bad := service(t, func(w http.ResponseWriter, r *http.Request) { hits++; w.WriteHeader(503) })
		f := newFixture(t, bad, bad)
		f.want("503", 503, "")(f.ask(get))
		if hits != 1 {
			t.Errorf("%d번 보냈다", hits)
		}
	})
}

// Transport 는 재사용한 연결이 답 없이 끊기면 GET 을 다시 보낸다. 요청이 이미 닿았을 수 있으므로 막는다.
func TestRequestThatReachedTheInstanceIsNotSentAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		hits, warm, gate := 0, true, make(chan struct{})
		f := newFixture(t, service(t, func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			hits++
			wait := warm
			mu.Unlock()
			if !wait {
				panic(http.ErrAbortHandler)
			}
			<-gate
		}))
		var wg sync.WaitGroup
		for range 5 { // 재사용할 연결을 여러 개 만든다
			wg.Go(func() { f.want("준비", 200, "")(f.ask(get)) })
		}
		synctest.Wait()
		close(gate)
		wg.Wait()
		mu.Lock()
		hits, warm = 0, false
		mu.Unlock()
		for _, raw := range []string{get, strings.Replace(get, "\r\n\r\n", "\r\nIdempotency-Key: k\r\n\r\n", 1)} {
			f.want("답 없이 끊김", 502, badGateway)(f.ask(raw))
		}
		if hits != 2 {
			t.Errorf("요청 2개를 %d번 보냈다", hits)
		}
	})
}

// ---- 동시 요청 상한 ----

func TestInFlightLimitAnswers503AtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		var mu sync.Mutex
		active := 0
		f := newFixture(t, service(t, func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			active++
			mu.Unlock()
			_, _ = io.WriteString(w, "data")
			_ = http.NewResponseController(w).Flush() // SSE 처럼 응답을 시작한 요청도 센다
			<-release
		}))
		var wg sync.WaitGroup
		for range upstream.MaxInFlight {
			wg.Go(func() { f.want("자리 안", 200, "data")(f.ask(get)) })
		}
		synctest.Wait()
		if active != upstream.MaxInFlight {
			t.Errorf("서비스에 닿은 요청 %d개. 연결을 기다리는 요청이 있으면 안 된다", active)
		}
		start := time.Now()
		for range 3 {
			f.want("넘는 요청", 503, unavailable)(f.ask(get))
		}
		if elapsed(start) != 0 {
			t.Errorf("%v 기다렸다", elapsed(start))
		}
		close(release)
		wg.Wait()
		f.wantFree()
		f.want("자리가 난 뒤", 200, "data")(f.ask(get))
	})
}

// ---- 실패가 섞여도 자리와 고루틴이 새지 않는다. 남은 고루틴이 있으면 synctest 가 실패한다 ----

func TestNoLeakAfterMixedFailures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		mixed := service(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.Header.Get("X-Case") {
			case "hang":
				hang(w, r)
			case "reset":
				panic(http.ErrAbortHandler)
			case "stall":
				_, _ = io.WriteString(w, "x")
				_ = http.NewResponseController(w).Flush()
				<-r.Context().Done()
			default:
				ok(w, r)
			}
		})
		f := newFixture(t, mixed, refused, mixed)
		var wg sync.WaitGroup
		for i := range 200 {
			wg.Go(func() {
				kind := []string{"ok", "hang", "reset", "stall"}[i%4]
				raw := []string{get, post, bigHead + "x", bigHead + strings.Repeat("x", big)}[i/4%4]
				raw = strings.Replace(raw, "\r\n\r\n", "\r\nX-Case: "+kind+"\r\n\r\n", 1)
				conn, reader := f.dial()
				go func() { _, _ = io.WriteString(conn, raw) }()
				if i%3 == 0 {
					time.AfterFunc(time.Duration(i)*time.Millisecond, func() { conn.Close() })
				}
				_, _, _ = read(reader)
				conn.Close()
			})
		}
		wg.Wait()
		time.Sleep(11 * time.Second)
		f.wantFree()
	})
}

func TestConnectFailureReason(t *testing.T) {
	for want, err := range map[string]error{
		"refused": dialError(syscall.ECONNREFUSED), "timeout": dialError(syscall.ETIMEDOUT), "unreachable": dialError(syscall.EHOSTUNREACH),
	} {
		if got := connectFailure(err); got != want {
			t.Errorf("%v: %q, want %q", err, got, want)
		}
	}
	for _, err := range []error{nil, io.EOF, dialError(syscall.EMFILE), dialError(syscall.ECONNRESET), &net.OpError{Op: "read", Err: syscall.ECONNREFUSED}, context.Canceled} {
		if got := connectFailure(err); got != "" {
			t.Errorf("%v: %q, want 연결 실패가 아님", err, got)
		}
	}
}

// 업로드를 끝내지 않고 응답도 읽지 않는 클라이언트가 자리를 계속 차지하면, 연결 512개로 서비스 하나를 막을 수 있다.
func TestClientThatNeitherSendsNorReadsIsClosed(t *testing.T) {
	flood := func(w io.Writer) {
		for {
			if _, err := w.Write(make([]byte, 64<<10)); err != nil {
				return
			}
		}
	}
	for name, tc := range map[string]struct {
		host   func(t *testing.T) host
		upload bool // 클라이언트가 본문을 계속 보낸다
		limit  time.Duration
	}{
		"업로드가 멈춤": {func(t *testing.T) host {
			return service(t, func(w http.ResponseWriter, _ *http.Request) {
				_ = http.NewResponseController(w).EnableFullDuplex()
				begin(w)
				flood(w)
			})
		}, false, requestTimeout},
		"서비스가 답하다가 연결을 끊음": {func(*testing.T) host {
			return func(context.Context) (net.Conn, error) {
				client, server := net.Pipe()
				go func() {
					_, _ = http.ReadRequest(bufio.NewReader(server))
					_, _ = io.WriteString(server, "HTTP/1.1 200 OK\r\nConnection: close\r\n\r\nx")
					time.Sleep(time.Millisecond) // begin 과 같은 이유로 쉰다
					time.AfterFunc(time.Second, func() { server.Close() })
					flood(server)
				}()
				return client, nil
			}
		}, true, upstreamTimeout + time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFixture(t, tc.host(t))
				conn, reader := f.dial()
				_, _ = io.WriteString(conn, bigHead+"x")
				if tc.upload {
					go func() { _, _ = io.WriteString(conn, strings.Repeat("x", big-1)) }()
				}
				if _, err := http.ReadResponse(reader, nil); err != nil {
					t.Fatal(err)
				}
				_, _ = reader.ReadByte()
				time.Sleep(tc.limit + time.Second)
				if f.log.String() != "" {
					t.Errorf("클라이언트가 멈춘 것을 서비스 장애로 남겼다: %s", f.log)
				}
				f.wantFree()
			})
		})
	}
}

// 응답을 다 받았으면 서비스의 일은 끝났다. 느린 클라이언트가 서비스의 자리를 차지하지 않는다.
func TestSlowReaderDoesNotHoldFinishedUpstream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, service(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "2")
			begin(w)
			_, _ = io.WriteString(w, "y")
		}))
		conn, reader := f.dial()
		_, _ = io.WriteString(conn, get)
		if _, err := http.ReadResponse(reader, nil); err != nil {
			t.Fatal(err)
		}
		_, _ = reader.ReadByte()
		time.Sleep(time.Second)
		f.wantFree()
	})
}

func TestRetryIntoFullInstanceIs503(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, refused, service(t, ok))
		for range 2 * upstream.MaxInFlight {
			if _, err := f.balancer.Pick(t.Context(), app); err != nil {
				t.Fatal(err)
			}
		}
		for range upstream.MaxInFlight {
			f.balancer.Release("10.0.0.1:1")
		}
		f.want("남은 인스턴스가 가득 참", 503, unavailable)(f.ask(get))
	})
}

type halfClosed struct {
	net.Conn
	wrote int
}

func (c *halfClosed) Read([]byte) (int, error)    { return 0, io.EOF }
func (c *halfClosed) Write(p []byte) (int, error) { c.wrote += len(p); return len(p), nil }

// 서비스가 보내는 쪽만 닫은 연결에 쓰면 요청이 전달되는데, Transport 는 끊긴 연결로 보고 다시 보낸다.
func TestNothingIsWrittenAfterUpstreamClosed(t *testing.T) {
	raw := &halfClosed{}
	conn := &upstreamConn{Conn: raw}
	_, _ = conn.Read(nil)
	if n, err := conn.Write([]byte("GET")); n != 0 || err == nil || raw.wrote != 0 {
		t.Errorf("Write = %d, %v, 전달 %d바이트", n, err, raw.wrote)
	}
}
