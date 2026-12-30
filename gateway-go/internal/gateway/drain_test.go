package gateway

import (
	"bufio"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// 종료 규칙은 NestJS 게이트웨이(gateway/src/proxy/http-drain.ts)와 같다.

func slowly(d time.Duration) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { time.Sleep(d); ok(w, r) }
}

func (f *fixture) wantStopped(start time.Time, want time.Duration) {
	f.t.Helper()
	<-f.stopped
	if got := elapsed(start); got != want {
		f.t.Errorf("신호 뒤 %v 에 끝났다, want %v", got, want)
	}
}

func readClose(t *testing.T, reader *bufio.Reader, status int, wantClose bool) string {
	t.Helper()
	res, err := http.ReadResponse(reader, nil)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	if res.StatusCode != status || res.Close != wantClose || err != nil {
		t.Errorf("%d close=%v %v, want %d close=%v", res.StatusCode, res.Close, err, status, wantClose)
	}
	return string(body)
}

func TestShutdownFinishesRequestInFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, service(t, slowly(300*time.Millisecond)))
		conn, reader := f.dial()
		_, _ = io.WriteString(conn, get)
		synctest.Wait()
		start := time.Now()
		close(f.stop)
		synctest.Wait()
		if _, err := f.listener.dial(t.Context()); err == nil {
			t.Error("새 연결을 받았다")
		}
		readClose(t, reader, 200, true)
		f.wantStopped(start, 300*time.Millisecond)
	})
}

func TestShutdownClosesIdleConnections(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, service(t, ok))
		conn, reader := f.dial()
		_, _ = io.WriteString(conn, get)
		readClose(t, reader, 200, false)
		synctest.Wait()
		start := time.Now()
		close(f.stop)
		if _, err := reader.ReadByte(); err != io.EOF {
			t.Error(err)
		}
		f.wantStopped(start, drainKeepAlive)
	})
}

// http.Server.Shutdown 은 열린 연결로 온 새 요청을 답 없이 끊는다. 신호 전에 keep-alive 를 약속받은 클라이언트의 요청은 처리한다.
func TestShutdownServesNewRequestOnOpenConnection(t *testing.T) {
	stream := func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "a")
		_ = http.NewResponseController(w).Flush()
		time.Sleep(time.Second)
		_, _ = io.WriteString(w, "b")
	}
	for name, tc := range map[string]struct {
		raw    string
		status int
	}{"요청": {get, 200}, "/ready": {"GET /ready HTTP/1.1\r\nHost: a\r\n\r\n", 503}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFixture(t, service(t, stream))
				conn, reader := f.dial()
				_, _ = io.WriteString(conn, get)
				if _, err := reader.Peek(1); err != nil { // 헤더가 신호 전에 나간다
					t.Fatal(err)
				}
				close(f.stop)
				if body := readClose(t, reader, 200, false); body != "ab" {
					t.Errorf("본문 %q", body)
				}
				time.Sleep(drainKeepAlive - time.Millisecond)
				_, _ = io.WriteString(conn, tc.raw)
				readClose(t, reader, tc.status, true)
				<-f.stopped
			})
		})
	}
}

func TestShutdownClosesConnectionThatStaysIdle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, service(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "a")
			_ = http.NewResponseController(w).Flush()
			time.Sleep(time.Second)
		}))
		conn, reader := f.dial()
		_, _ = io.WriteString(conn, get)
		_, _ = reader.Peek(1)
		start := time.Now()
		close(f.stop)
		readClose(t, reader, 200, false)
		f.wantStopped(start, time.Second+drainKeepAlive)
	})
}

// 막 연결해서 아직 요청을 보내지 않은 클라이언트도 잠깐 기다린다. 요청 없는 예비 연결이 종료를 늦추면 안 된다.
func TestShutdownWaitsBrieflyForFirstRequest(t *testing.T) {
	for name, delay := range map[string]time.Duration{"요청이 옴": drainKeepAlive - time.Millisecond, "요청이 없음": 0} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFixture(t, service(t, ok))
				conn, reader := f.dial()
				synctest.Wait()
				start := time.Now()
				close(f.stop)
				if delay == 0 {
					f.wantStopped(start, drainKeepAlive)
					return
				}
				time.Sleep(delay)
				_, _ = io.WriteString(conn, get)
				readClose(t, reader, 200, true)
				f.wantStopped(start, delay)
			})
		})
	}
}

func TestShutdownDeadlineClosesStreams(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, service(t, func(w http.ResponseWriter, r *http.Request) {
			for r.Context().Err() == nil {
				_, _ = io.WriteString(w, "x")
				_ = http.NewResponseController(w).Flush()
				time.Sleep(time.Second)
			}
		}))
		conn, reader := f.dial()
		_, _ = io.WriteString(conn, get)
		start := time.Now()
		close(f.stop)
		if status, _, err := read(reader); status != 200 || err == nil {
			t.Errorf("%d %v, want 끊긴 200", status, err)
		}
		f.wantStopped(start, ShutdownDeadline)
		if got := strings.Count(f.log.String(), "still open"); got != 1 {
			t.Errorf("로그: %s", f.log)
		}
		f.wantFree()
	})
}

// 느린 클라이언트가 받는 중인 응답의 끝을 자르지 않는다.
func TestShutdownDoesNotCutSlowReader(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t, service(t, func(w http.ResponseWriter, r *http.Request) { begin(w); _, _ = w.Write(make([]byte, 50_000)) }))
		conn, reader := f.dial()
		_, _ = io.WriteString(conn, get)
		res, err := http.ReadResponse(reader, nil)
		if err != nil {
			t.Fatal(err)
		}
		close(f.stop)
		total := 0
		for buf := make([]byte, 5000); err == nil; time.Sleep(200 * time.Millisecond) {
			var n int
			n, err = res.Body.Read(buf)
			total += n
		}
		if total != 50_001 || err != io.EOF {
			t.Errorf("%d바이트, %v", total, err)
		}
	})
}

func TestReady(t *testing.T) {
	addr := start(t, `[]`, instances())
	for raw, want := range map[string]struct {
		status int
		body   string
	}{
		"GET /ready":     {200, `{"status":"ok"}`},
		"GET /ready?x=1": {200, `{"status":"ok"}`},
		"HEAD /ready":    {200, ""},
		"POST /ready":    {401, unauthorized},
		"GET /ready/":    {401, unauthorized},
		"GET /ready/x":   {401, unauthorized},
		"GET /READY":     {401, unauthorized},
		"GET /readyz":    {401, unauthorized},
	} {
		method, target, _ := strings.Cut(raw, " ")
		res, body := send(t, addr, req(method, target))
		wantResponse(t, raw, res, body, want.status, want.body)
	}
	res, body := send(t, addr, req("GET", "/ready/x", bearer(nil)))
	wantResponse(t, "토큰이 있는 하위 경로", res, body, 404, notFound)
}
