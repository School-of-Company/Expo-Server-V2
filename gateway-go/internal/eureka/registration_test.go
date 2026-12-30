package eureka

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// registry 는 메모리 안의 Eureka 서버다. answer 가 상태 코드를 정하고, 0 이면 답하지 않는다.
type registry struct {
	mu     sync.Mutex
	calls  []string
	bodies []string
	answer func(call string) int
}

func (r *registry) RoundTrip(req *http.Request) (*http.Response, error) {
	call := req.Method + " " + req.URL.Host + req.URL.EscapedPath()
	r.mu.Lock()
	r.calls = append(r.calls, call)
	if req.Body != nil {
		body, _ := io.ReadAll(req.Body)
		r.bodies = append(r.bodies, string(body))
	}
	status := r.answer(call)
	r.mu.Unlock()
	if status == 0 {
		<-req.Context().Done()
		return nil, req.Context().Err()
	}
	if status < 0 {
		return nil, errors.New("connection refused")
	}
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: http.NoBody, Request: req}, nil
}

func (r *registry) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	calls := r.calls
	r.calls = nil
	return calls
}

const (
	post = "POST e/eureka/apps/EXPO-GATEWAY"
	put  = "PUT e/eureka/apps/EXPO-GATEWAY/gw-1%3Aexpo-gateway%3A3000"
	del  = "DELETE e/eureka/apps/EXPO-GATEWAY/gw-1%3Aexpo-gateway%3A3000"
)

func setup(t *testing.T, answer func(string) int, urls ...string) (*registry, *Registration, *strings.Builder) {
	t.Helper()
	if urls == nil {
		urls = []string{"http://e/eureka"}
	}
	c, err := New(urls, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	server := &registry{answer: answer}
	c.http.Transport = server
	var log strings.Builder
	r := c.Registration(Self{HostName: "gw-1", IPAddr: "10.0.0.9", Port: 3000}, 30*time.Second, 90*time.Second, slog.New(slog.NewTextHandler(&log, nil)))
	return server, r, &log
}

func always(status int) func(string) int { return func(string) int { return status } }

func want(t *testing.T, server *registry, calls ...string) {
	t.Helper()
	if got := server.take(); !(len(got) == 0 && len(calls) == 0) && !reflect.DeepEqual(got, calls) {
		t.Errorf("Eureka 호출 %q\nwant %q", got, calls)
	}
}

func TestRegistrationLifeCycle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		server, r, log := setup(t, always(200))
		if err := r.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		want(t, server, post)
		time.Sleep(30*time.Second - time.Millisecond)
		want(t, server)
		time.Sleep(time.Millisecond)
		synctest.Wait()
		want(t, server, put)
		time.Sleep(30 * time.Second)
		synctest.Wait()
		want(t, server, put)
		r.Stop()
		want(t, server, del)
		time.Sleep(time.Minute)
		want(t, server)
		if log.Len() != 0 {
			t.Errorf("정상 동작에 로그가 있다: %s", log)
		}
	})
}

// 본문은 @school-of-company/nestjs-eureka 의 buildRegistrationBody 와 같다.
func TestRegistrationBody(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		server, r, _ := setup(t, always(204))
		if err := r.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer r.Stop()
		var got, wanted any
		_ = json.Unmarshal([]byte(server.bodies[0]), &got)
		_ = json.Unmarshal([]byte(`{"instance":{"instanceId":"gw-1:expo-gateway:3000","hostName":"gw-1","app":"EXPO-GATEWAY","ipAddr":"10.0.0.9","status":"UP",
			"port":{"$":3000,"@enabled":true},"securePort":{"$":0,"@enabled":false},"vipAddress":"expo-gateway","secureVipAddress":"expo-gateway",
			"dataCenterInfo":{"@class":"com.netflix.appinfo.InstanceInfo$DefaultDataCenterInfo","name":"MyOwn"},
			"leaseInfo":{"renewalIntervalInSecs":30,"durationInSecs":90},"metadata":{},"lastDirtyTimestamp":946684800000}}`), &wanted)
		if !reflect.DeepEqual(got, wanted) {
			t.Errorf("본문 %s", server.bodies[0])
		}
	})
}

func TestStartFailure(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		calls  []string
	}{
		"거부(4xx)는 등록되지 않았다": {403, []string{post}},
		"5xx 는 등록됐을 수 있다":   {500, []string{post, del}},
		"연결 실패는 등록됐을 수 있다":  {-1, []string{post, del}},
		"답이 없으면 등록됐을 수 있다":  {0, []string{post, del}},
		"리다이렉트는 확정된 실패로 본다": {302, []string{post}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				server, r, _ := setup(t, func(call string) int {
					if strings.HasPrefix(call, "POST") {
						return tc.status
					}
					return 200
				})
				if err := r.Start(t.Context()); err == nil {
					t.Fatal("등록 실패는 시작 실패다")
				}
				want(t, server, tc.calls...)
				time.Sleep(time.Hour)
				want(t, server)
			})
		})
	}
}

func TestHeartbeatFailures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		status := map[string]int{"POST": 204, "PUT": 404, "DELETE": 200}
		server, r, log := setup(t, func(call string) int { return status[strings.Fields(call)[0]] })
		if err := r.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		server.take()
		tick := func() { time.Sleep(30 * time.Second); synctest.Wait() }
		set := func(method string, code int) { server.mu.Lock(); status[method] = code; server.mu.Unlock() }

		tick()
		want(t, server, put, post) // 404 면 바로 다시 등록한다
		set("POST", 500)
		tick()
		want(t, server, put, post)
		set("PUT", 500)
		tick()
		want(t, server, put) // 404 가 아니면 다시 등록하지 않는다
		set("PUT", 200)
		tick()
		want(t, server, put)
		r.Stop()
		want(t, server, del)
		for _, message := range []string{"re-registering", "re-registration", "heartbeat failed"} {
			if !strings.Contains(log.String(), message) {
				t.Errorf("로그에 %q 가 없다: %s", message, log)
			}
		}
	})
}

func TestStopCancelsCallInFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		server, r, log := setup(t, func(call string) int {
			if strings.HasPrefix(call, "PUT") {
				return 0
			}
			return 200
		})
		if err := r.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(31 * time.Second)
		start := time.Now()
		r.Stop()
		if waited := time.Since(start); waited != 0 {
			t.Errorf("멈춘 갱신을 %v 기다렸다", waited)
		}
		want(t, server, post, put, del)
		if log.Len() != 0 {
			t.Errorf("종료로 취소한 갱신을 장애로 남겼다: %s", log)
		}
	})
}

// 갱신이 끝나기 전에 해제하면, 갱신의 404 뒤에 하는 재등록이 해제보다 늦게 도착해 종료한 게이트웨이가 등록에 남는다.
func TestStopDeregistersAfterHeartbeatEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var r *Registration
		_, r, _ = setup(t, func(call string) int {
			switch {
			case strings.HasPrefix(call, "PUT"):
				return 0
			case strings.HasPrefix(call, "DELETE"):
				select {
				case <-r.done:
				default:
					t.Error("갱신이 끝나기 전에 해제했다")
				}
			}
			return 200
		})
		if err := r.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(31 * time.Second)
		r.Stop()
	})
}

func TestSignalDuringInitialRegistration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		server, r, _ := setup(t, func(call string) int {
			if strings.HasPrefix(call, "POST") {
				return 0
			}
			return 404
		})
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(time.Second, cancel)
		start := time.Now()
		if err := r.Start(ctx); err == nil {
			t.Error("취소된 등록은 실패다")
		}
		if waited := time.Since(start); waited != time.Second {
			t.Errorf("%v 뒤에 끝났다", waited)
		}
		want(t, server, post, del)
	})
}

// 등록과 갱신은 답한 서버 하나면 되지만, 해제는 모든 서버에 보낸다.
func TestSeveralServers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		server, r, log := setup(t, func(call string) int {
			if strings.Contains(call, " a/") {
				return 503
			}
			return 200
		}, "http://a", "http://e/eureka")
		if err := r.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(30 * time.Second)
		synctest.Wait()
		r.Stop()
		onA := func(call string) string { return strings.Replace(call, "e/eureka", "a", 1) }
		calls := server.take()
		slices.Sort(calls[3:]) // 해제는 동시에 보내 순서가 없다
		if expected := []string{onA(post), post, put, onA(del), del}; !slices.Equal(calls, expected) {
			t.Errorf("Eureka 호출 %q\nwant %q", calls, expected)
		}
		if !strings.Contains(log.String(), "deregister failed") {
			t.Errorf("해제 실패 로그가 없다: %s", log)
		}
	})
}

// main 은 해제가 끝나기를 기다린다. 서버 수나 설정한 제한 시간만큼 늘어나면 컨테이너가 강제로 끝난다.
func TestStopTimeIsBounded(t *testing.T) {
	for name, tc := range map[string]struct{ request, want time.Duration }{
		"답하지 않는 서버 여러 대": {5 * time.Second, 5 * time.Second},
		"긴 제한 시간":        {time.Minute, deregisterTimeout},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				server, r, log := setup(t, func(call string) int {
					if strings.HasPrefix(call, "DELETE") {
						return 0
					}
					return 200
				}, "http://a", "http://b", "http://c")
				r.client.http.Timeout = tc.request
				if err := r.Start(t.Context()); err != nil {
					t.Fatal(err)
				}
				server.take()
				start := time.Now()
				r.Stop()
				if got := time.Since(start); got != tc.want {
					t.Errorf("해제에 %v 걸렸다, want %v", got, tc.want)
				}
				if got := len(server.take()); got != 3 {
					t.Errorf("서버 %d대에 해제를 보냈다, want 3대", got)
				}
				if got := strings.Count(log.String(), "deregister failed"); got != 3 {
					t.Errorf("실패 로그 %d줄, want 3줄: %s", got, log)
				}
			})
		})
	}
}

// ---- eureka-options.factory.spec.ts ----

func TestPrometheusMetadata(t *testing.T) {
	want := map[string]string{"prometheus.scrape": "true", "prometheus.port": "9464", "prometheus.path": "/metrics"}
	for _, tt := range []struct {
		host   string
		port   int
		ipAddr string
		want   map[string]string
	}{
		{"10.0.0.9", 9464, "10.0.0.9", want},
		{"0.0.0.0", 9464, "10.0.0.9", want},
		{"::", 9464, "10.0.0.9", want},
		{"::", 9464, "fd00::1", want},
		{"0.0.0.0", 9464, "fd00::1", nil},
		{"0.0.0.0", 9464, "gateway.internal", nil},
		{"127.0.0.1", 9464, "10.0.0.9", nil},
		{"10.0.0.9", 0, "10.0.0.9", nil},
	} {
		if got := PrometheusMetadata(tt.host, tt.port, tt.ipAddr); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s:%d %s: %v", tt.host, tt.port, tt.ipAddr, got)
		}
	}
	synctest.Test(t, func(t *testing.T) {
		server, r, _ := setup(t, always(204))
		r.self.Metadata = want
		if err := r.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer r.Stop()
		if !strings.Contains(server.bodies[0], `"metadata":{"prometheus.path":"/metrics","prometheus.port":"9464","prometheus.scrape":"true"}`) {
			t.Errorf("본문 %s", server.bodies[0])
		}
	})
}

// 운영 화면은 message 만 보여 준다. 이유가 거기에 있어야 하고, 비밀번호나 서버가 보낸 내용은 없어야 한다.
func TestFailureReasonIsInMessage(t *testing.T) {
	garbage, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer garbage.Close()
	go func() {
		for {
			conn, err := garbage.Accept()
			if err != nil {
				return
			}
			_, _ = http.ReadRequest(bufio.NewReader(conn))
			_, _ = io.WriteString(conn, "SECRET answer\r\n\r\n")
			conn.Close()
		}
	}()
	base := garbage.Addr().String() + "/eureka"
	c, err := New([]string{"http://user:SECRET@" + base}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	fails := func(reason string) {
		t.Helper()
		var log strings.Builder
		r := c.Registration(Self{HostName: "gw-1", IPAddr: "10.0.0.9", Port: 3000}, time.Second, time.Second, slog.New(slog.NewJSONHandler(&log, nil)))
		r.deregister("during shutdown")
		var line struct{ Msg string }
		_ = json.Unmarshal([]byte(log.String()), &line)
		_, err := c.Instances(t.Context(), "app")
		for _, got := range []string{strings.TrimPrefix(line.Msg, "Eureka deregister failed during shutdown: "), fmt.Sprint(err)} {
			if !strings.HasPrefix(got, "Could not reach Eureka at http://"+base+": ") || !strings.Contains(got, reason) || strings.Contains(got, "SECRET") {
				t.Errorf("%q, want %q", got, reason)
			}
		}
	}
	fails("malformed HTTP")
	garbage.Close()
	fails("connection refused")
}
