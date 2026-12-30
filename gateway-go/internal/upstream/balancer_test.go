package upstream

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"gateway-go/internal/config"
	"gateway-go/internal/eureka"
	"gateway-go/internal/metrics"
)

var (
	a = eureka.Instance{IPAddr: "10.0.0.1", Port: 1, Status: "UP"}
	b = eureka.Instance{IPAddr: "10.0.0.2", Port: 2, Status: "UP"}

	errDown = errors.New("down")
)

const hostA, hostB = "10.0.0.1:1", "10.0.0.2:2"

// fake 은 Eureka 응답을 바꿔 가며 호출 횟수를 센다.
type fake struct {
	mu        sync.Mutex
	calls     int
	instances []eureka.Instance
	err       error
	delay     time.Duration
}

func (f *fake) set(err error, delay time.Duration, instances ...eureka.Instance) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err, f.delay, f.instances = err, delay, instances
}

func (f *fake) lookup(context.Context, string) ([]eureka.Instance, error) {
	f.mu.Lock()
	f.calls++
	instances, err, delay := f.instances, f.err, f.delay
	f.mu.Unlock()
	time.Sleep(delay)
	return instances, err
}

func setup(t *testing.T, instances ...eureka.Instance) (*fake, *Balancer, *bytes.Buffer) {
	f := &fake{instances: instances}
	log := &bytes.Buffer{}
	return f, NewBalancer(f.lookup, config.Upstream{AllowedPorts: config.PortRange{Min: 1, Max: 65535}}, slog.New(slog.NewTextHandler(log, nil)), metrics.New()), log
}

func wantHost(t *testing.T, lb *Balancer, want string) {
	t.Helper()
	if got, err := lb.Pick(t.Context(), "app"); got != want || err != nil {
		t.Errorf("Pick = %q, %v, want %q", got, err, want)
	}
}

func wantErr(t *testing.T, lb *Balancer, want error) {
	t.Helper()
	if got, err := lb.Pick(t.Context(), "app"); !errors.Is(err, want) {
		t.Errorf("Pick = %q, %v, want %v", got, err, want)
	}
}

func (f *fake) wantCalls(t *testing.T, want int) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls != want {
		t.Errorf("Eureka 조회 %d번, want %d번", f.calls, want)
	}
}

func TestPickRoundRobinOverUsableInstances(t *testing.T) {
	down, noPort, meta := a, a, a
	down.Status, noPort.Port, meta.IPAddr = "DOWN", 0, "169.254.169.254"
	v6 := eureka.Instance{IPAddr: "::1", Port: 3, Status: "UP"}
	_, lb, log := setup(t, down, a, noPort, b, meta, v6)
	for _, want := range []string{hostA, hostB, "[::1]:3", hostA} {
		wantHost(t, lb, want)
	}
	if got := strings.Count(log.String(), "outside the upstream policy"); got != 1 {
		t.Errorf("정책 거부 로그 %d줄, want 1줄: %s", got, log)
	}
}

func TestPickWithoutUsableInstance(t *testing.T) {
	down, meta := a, a
	down.Status, meta.IPAddr = "OUT_OF_SERVICE", "::ffff:169.254.169.254"
	for name, instances := range map[string][]eureka.Instance{"0개": nil, "모두 DOWN": {down}, "모두 정책 거부": {meta}} {
		t.Run(name, func(t *testing.T) {
			_, lb, _ := setup(t, instances...)
			wantErr(t, lb, ErrNoHealthyInstance)
		})
	}
}

func TestCacheTTL(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, lb, _ := setup(t, a)
		wantHost(t, lb, hostA)
		time.Sleep(cacheTTL - time.Millisecond)
		f.set(nil, 0, b)
		wantHost(t, lb, hostA)
		f.wantCalls(t, 1)
		time.Sleep(time.Millisecond)
		wantHost(t, lb, hostB)
		f.wantCalls(t, 2)

		// 빈 답도 캐시를 바꾼다. 예전 인스턴스를 계속 쓰면 안 된다.
		f.set(nil, 0)
		time.Sleep(cacheTTL)
		wantErr(t, lb, ErrNoHealthyInstance)
		wantErr(t, lb, ErrNoHealthyInstance)
		f.wantCalls(t, 3)
	})
}

func TestConcurrentRequestsShareOneLookup(t *testing.T) {
	for name, tc := range map[string]struct{ err, want error }{"성공": {nil, nil}, "실패": {errDown, ErrLookup}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f, lb, _ := setup(t)
				f.set(tc.err, 50*time.Millisecond, a)
				var wg sync.WaitGroup
				for range 20 {
					wg.Go(func() {
						if _, err := lb.Pick(t.Context(), "app"); !errors.Is(err, tc.want) {
							t.Errorf("err = %v, want %v", err, tc.want)
						}
					})
				}
				wg.Wait()
				f.wantCalls(t, 1)
				// 쓸 수 있는 답이 없으면 다음 요청이 바로 다시 조회한다.
				f.set(nil, 0, a)
				wantHost(t, lb, hostA)
			})
		})
	}
}

func TestAppsAreIndependent(t *testing.T) {
	calls := map[string]int{}
	lb := NewBalancer(func(_ context.Context, app string) ([]eureka.Instance, error) {
		calls[app]++
		return map[string][]eureka.Instance{"a": {a}, "b": {b}}[app], nil
	}, config.Upstream{AllowedPorts: config.PortRange{Min: 1, Max: 65535}}, slog.New(slog.DiscardHandler), metrics.New())
	for _, tc := range [][2]string{{"a", hostA}, {"b", hostB}, {"a", hostA}} {
		if got, err := lb.Pick(t.Context(), tc[0]); got != tc[1] || err != nil {
			t.Errorf("Pick(%s) = %q, %v", tc[0], got, err)
		}
	}
	if calls["a"] != 1 || calls["b"] != 1 {
		t.Errorf("조회 횟수: %v", calls)
	}
}

func TestStaleInstancesWhileEurekaFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, lb, log := setup(t, a)
		wantHost(t, lb, hostA)
		f.set(errDown, 0)

		time.Sleep(cacheTTL)
		for range 5 {
			wantHost(t, lb, hostA)
		}
		f.wantCalls(t, 2) // 방금 실패했으면 TTL 동안 다시 조회하지 않는다
		time.Sleep(cacheTTL)
		wantHost(t, lb, hostA)
		f.wantCalls(t, 3)
		if got := strings.Count(log.String(), "using the last known instances"); got != 1 {
			t.Errorf("장애 로그 %d줄, want 1줄", got)
		}

		time.Sleep(maxStale - 2*cacheTTL)
		wantHost(t, lb, hostA) // 정확히 30초까지는 쓴다
		time.Sleep(time.Millisecond)
		wantErr(t, lb, ErrLookup)

		f.set(nil, 0, b)
		wantHost(t, lb, hostB)
	})
}

func TestHangingEureka(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, lb, _ := setup(t, a)
		wantHost(t, lb, hostA)
		time.Sleep(cacheTTL)
		f.set(nil, 5*time.Second, b)

		start := time.Now()
		wantHost(t, lb, hostA)
		if waited := time.Since(start); waited != lookupWait {
			t.Errorf("첫 요청이 %v 기다렸다, want %v", waited, lookupWait)
		}
		// 기다리는 시간은 조회마다 한 번이다. 뒤의 요청은 기다리지 않는다.
		for range 2 {
			start = time.Now()
			wantHost(t, lb, hostA)
			if waited := time.Since(start); waited != 0 {
				t.Errorf("다음 요청이 %v 기다렸다", waited)
			}
			time.Sleep(time.Second)
		}
		f.wantCalls(t, 2)
		time.Sleep(3 * time.Second)
		wantHost(t, lb, hostB) // 뒤에서 끝난 조회 결과를 쓴다
		f.wantCalls(t, 2)
	})
}

func TestHangingEurekaPastStaleLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, lb, _ := setup(t, a)
		wantHost(t, lb, hostA)
		time.Sleep(maxStale - 100*time.Millisecond)
		f.set(errDown, 5*time.Second)
		start := time.Now()
		wantErr(t, lb, ErrLookup) // 기다리는 동안 마지막 답이 만료되면 조회가 끝날 때까지 기다린다
		if waited := time.Since(start); waited != 5*time.Second {
			t.Errorf("%v 기다렸다, want 5s", waited)
		}
	})
}

func TestPickStopsWhenClientLeaves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, lb, _ := setup(t)
		f.set(nil, time.Second, a)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
		defer cancel()
		if _, err := lb.Pick(ctx, "app"); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v", err)
		}
		// 한 클라이언트가 떠나도 함께 쓰는 조회는 계속된다.
		wantHost(t, lb, hostA)
		f.wantCalls(t, 1)
	})
}

type blockedWriter struct{ entered, release chan struct{} }

func (w blockedWriter) Write(p []byte) (int, error) {
	w.entered <- struct{}{}
	<-w.release
	return len(p), nil
}

// 로그 출력이 막혀도 로그를 남기지 않는 요청은 계속 처리한다.
func TestBlockedLogDoesNotBlockOtherRequests(t *testing.T) {
	w := blockedWriter{make(chan struct{}, 10), make(chan struct{})}
	lb := NewBalancer(func(_ context.Context, app string) ([]eureka.Instance, error) {
		if app == "bad" {
			return []eureka.Instance{{IPAddr: "169.254.169.254", Port: 1, Status: "UP"}}, nil
		}
		return []eureka.Instance{a}, nil
	}, config.Upstream{AllowedPorts: config.PortRange{Min: 1, Max: 65535}}, slog.New(slog.NewTextHandler(w, nil)), metrics.New())
	var wg sync.WaitGroup
	defer wg.Wait()
	defer close(w.release)
	wg.Go(func() { _, _ = lb.Pick(t.Context(), "bad") })
	<-w.entered
	done := make(chan struct{})
	go func() {
		_, _ = lb.Pick(context.Background(), "good")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Error("막힌 로그가 다른 앱의 요청을 멈췄다")
	}
}
