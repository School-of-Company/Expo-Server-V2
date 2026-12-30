package upstream

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"gateway-go/internal/eureka"
	"gateway-go/internal/metrics"
)

// wantSeries 는 "이름{라벨}" 마다 값을 본다. 값이 빈 문자열이면 없어야 한다.
func wantSeries(t *testing.T, m *metrics.Metrics, want map[string]string) {
	t.Helper()
	w := httptest.NewRecorder()
	m.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	got := map[string]string{}
	for line := range strings.Lines(w.Body.String()) {
		if i := strings.LastIndexByte(line, ' '); i > 0 {
			got[line[:i]] = strings.TrimSpace(line[i:])
		}
	}
	for series, value := range want {
		if got["gateway_"+series] != value {
			t.Errorf("%s = %q, want %q", series, got["gateway_"+series], value)
		}
	}
}

// ---- load-balancer.service.spec.ts 의 메트릭 ----

func TestLookupMetricsSkipCacheHits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, lb, _ := setup(t, a)
		f.set(nil, 20*time.Millisecond, a)
		for range 5 {
			wantHost(t, lb, hostA)
		}
		wantSeries(t, lb.metrics, map[string]string{
			`eureka_lookup_duration_seconds_count{app="app"}`: "1", `eureka_lookup_duration_seconds_sum{app="app"}`: "0.02", `eureka_lookup_failures_total{app="app"}`: "",
			`upstream_quarantined_instances{app="app"}`: "0", `upstream_healthy_instances{app="app"}`: "",
		})
		f.set(errDown, 0)
		time.Sleep(cacheTTL)
		wantHost(t, lb, hostA)
		wantHost(t, lb, hostA) // 방금 실패해서 다시 조회하지 않는다
		wantSeries(t, lb.metrics, map[string]string{`eureka_lookup_duration_seconds_count{app="app"}`: "2", `eureka_lookup_failures_total{app="app"}`: "1"})
	})
}

func TestQuarantineMetrics(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, lb, _ := setup(t, a, b)
		wantHost(t, lb, hostA)
		lb.ConnectFailed(t.Context(), "app", hostA, "refused")
		lb.ConnectFailed(t.Context(), "app", hostA, "timeout") // 이미 격리돼 있다
		wantHost(t, lb, hostB)
		wantSeries(t, lb.metrics, map[string]string{
			`upstream_connect_failures_total{app="app",reason="refused"}`: "1", `upstream_connect_failures_total{app="app",reason="timeout"}`: "1",
			`upstream_quarantines_total{app="app"}`: "1", `upstream_quarantined_instances{app="app"}`: "1",
		})
		lb.ConnectFailed(t.Context(), "app", hostB, "unreachable")
		_, _ = lb.Pick(t.Context(), "app") // 모두 격리돼도 개수는 그대로 알린다
		wantSeries(t, lb.metrics, map[string]string{`upstream_quarantines_total{app="app"}`: "2", `upstream_quarantined_instances{app="app"}`: "2"})
		time.Sleep(quarantineTime)
		f.set(nil, 0, a, b)
		_, _ = lb.Pick(t.Context(), "app")
		wantSeries(t, lb.metrics, map[string]string{`upstream_quarantined_instances{app="app"}`: "0"})
	})
}

func TestRejectedInstancesAreCountedPerRequest(t *testing.T) {
	_, lb, _ := setup(t, a, eureka.Instance{IPAddr: "169.254.169.254", Port: 80, Status: "UP"}, eureka.Instance{IPAddr: "10.0.0.9", Port: eureka.InvalidPort, Status: "UP"}, eureka.Instance{IPAddr: "169.254.0.1", Port: 80, Status: "DOWN"})
	wantHost(t, lb, hostA)
	wantHost(t, lb, hostA)
	wantSeries(t, lb.metrics, map[string]string{`upstream_rejected_instances_total{app="app"}`: "4"})
}

// ---- upstream-health.poller.spec.ts ----

func TestPollInstances(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var failing error
		calls := 0
		lookup := func(_ context.Context, app string) ([]eureka.Instance, error) {
			mu.Lock()
			defer mu.Unlock()
			calls++
			if app == "empty" {
				return []eureka.Instance{{Status: "DOWN", Port: 1}, {Status: "UP"}}, nil
			}
			return []eureka.Instance{a, b, {Status: "DOWN", Port: 3}}, failing
		}
		m := metrics.New()
		var log strings.Builder
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			PollInstances(ctx, lookup, []string{"app", "empty"}, slog.New(slog.NewTextHandler(&log, nil)), m)
			close(done)
		}()
		synctest.Wait()
		wantSeries(t, m, map[string]string{
			`upstream_healthy_instances{app="app"}`: "2", `upstream_healthy_instances{app="empty"}`: "0",
			`eureka_lookup_duration_seconds_count{app="app"}`: "", `upstream_poll_failures_total{app="app"}`: "",
		})
		mu.Lock()
		failing = errDown
		mu.Unlock()
		time.Sleep(pollInterval)
		synctest.Wait()
		wantSeries(t, m, map[string]string{`upstream_healthy_instances{app="app"}`: "", `upstream_healthy_instances{app="empty"}`: "0", `upstream_poll_failures_total{app="app"}`: "1", `eureka_lookup_failures_total{app="app"}`: ""})
		if got := strings.Count(log.String(), "Eureka poll failed for app: down"); got != 1 {
			t.Errorf("로그 %s", log.String())
		}
		mu.Lock()
		failing = nil
		mu.Unlock()
		time.Sleep(pollInterval)
		synctest.Wait()
		wantSeries(t, m, map[string]string{`upstream_healthy_instances{app="app"}`: "2"})
		cancel()
		<-done
		if calls != 6 {
			t.Errorf("조회 %d번, want 6번", calls)
		}
	})
}

// 조회가 간격보다 오래 걸리면 겹치거나 바로 이어 하지 않고 다음 10초 자리에 한다. 종료하면서 취소한 조회는 실패로 세지 않는다.
func TestSlowPollDoesNotOverlap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		running, most := 0, 0
		var starts []time.Duration
		began := time.Now()
		lookup := func(ctx context.Context, _ string) ([]eureka.Instance, error) {
			running++
			starts = append(starts, time.Since(began))
			most = max(most, running)
			defer func() { running-- }()
			select {
			case <-time.After(25 * time.Second):
				return nil, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		m := metrics.New()
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			PollInstances(ctx, lookup, []string{"app"}, slog.New(slog.DiscardHandler), m)
			close(done)
		}()
		time.Sleep(65 * time.Second)
		cancel()
		<-done
		if want := []time.Duration{0, 30 * time.Second, 60 * time.Second}; !slices.Equal(starts, want) {
			t.Errorf("조회를 시작한 때 %v, want %v", starts, want)
		}
		if most != 1 {
			t.Errorf("조회 %d개가 겹쳤다", most)
		}
		wantSeries(t, m, map[string]string{`upstream_poll_failures_total{app="app"}`: ""})
	})
}
