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

func healthy(instance eureka.Instance) bool { return instance.Status == "UP" && instance.Port != 0 }

// PollInstances 는 요청이 없는 동안의 장애도 메트릭에 보이게 한다. 요청 경로의 조회 메트릭은 건드리지 않는다.
func PollInstances(ctx context.Context, lookup LookupFunc, apps []string, log *slog.Logger, m *metrics.Metrics) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		var wg sync.WaitGroup
		for _, app := range apps {
			wg.Go(func() { poll(ctx, lookup, app, log, m) })
		}
		wg.Wait()
		select { // 조회하는 동안 밀린 차례를 버린다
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
