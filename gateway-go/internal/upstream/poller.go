package upstream

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"gateway-go/internal/eureka"
	"gateway-go/internal/metrics"
)

const pollInterval = 10 * time.Second

// healthy 는 Eureka 가 UP 이라고 하고 HTTP 포트가 있는 인스턴스다. 실제로 닿는지는 알 수 없다.
func healthy(instance eureka.Instance) bool { return instance.Status == "UP" && instance.Port != 0 }

// PollInstances 는 ctx 가 끝날 때까지 앱마다 UP 인스턴스 수를 센다. 요청이 없는 동안의 장애도 메트릭에 보이게 한다.
// 요청 경로의 조회 메트릭은 건드리지 않는다. 실패는 로그와 메트릭으로만 남는다.
func PollInstances(ctx context.Context, lookup LookupFunc, apps []string, log *slog.Logger, m *metrics.Metrics) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		var wg sync.WaitGroup
		for _, app := range apps {
			wg.Go(func() { poll(ctx, lookup, app, log, m) })
		}
		wg.Wait() // 느린 조회가 겹치지 않는다
		select {  // 조회하는 동안 지난 차례는 건너뛴다. 남겨 두면 쉬지 않고 이어서 조회한다
		case <-ticker.C:
		default:
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func poll(ctx context.Context, lookup LookupFunc, app string, log *slog.Logger, m *metrics.Metrics) {
	instances, err := lookup(ctx, app)
	if ctx.Err() != nil {
		return // 종료 중이다. 실패가 아니다
	}
	if err != nil {
		m.PollFailure(app)
		log.Warn(fmt.Sprintf("Eureka poll failed for %s: %v", app, err))
		return
	}
	count := 0
	for _, instance := range instances {
		if healthy(instance) {
			count++
		}
	}
	m.HealthyInstances(app, count)
}
