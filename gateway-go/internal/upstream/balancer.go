// Package upstream 은 요청을 보낼 인스턴스를 고른다. 동작은 gateway/src/proxy/load-balancer.service.ts 와 같다.
package upstream

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"slices"
	"strconv"
	"sync"
	"time"

	"gateway-go/internal/config"
	"gateway-go/internal/eureka"
	"gateway-go/internal/metrics"
)

const (
	// cacheTTL 은 Eureka 자신의 응답 캐시(약 30초)보다 훨씬 짧아 정보가 거의 더 늦어지지 않는다.
	cacheTTL = 2 * time.Second
	// maxStale 은 Eureka 가 실패하거나 멈췄을 때 마지막 답을 대신 쓰는 한도다.
	maxStale = 30 * time.Second
	// lookupWait 를 넘기면 마지막 답을 쓰고 조회는 뒤에서 계속한다. 멈춘 Eureka 가 모든 요청을 붙잡지 않게 한다.
	lookupWait = 200 * time.Millisecond

	maxLoggedRejections = 1000

	// quarantineTime 동안 연결에 실패한 인스턴스를 고르지 않는다. 죽은 인스턴스가 Eureka 에서 사라지는 데는 몇 분이 걸린다.
	quarantineTime = 10 * time.Second
	// probeTime 은 격리가 끝난 인스턴스에 한 요청만 보내고 결과를 기다리는 시간이다. 연결 제한 시간(2초)보다 길어야 한다. 그동안
	// 다른 요청도 보내면 아직 죽은 인스턴스에서 함께 실패한다.
	probeTime = 3 * time.Second

	// MaxInFlight 는 인스턴스 하나에 동시에 보내는 요청의 상한이다. 연결 수의 한도와 같아서 연결을 기다리는 요청이 없다.
	// 넘는 요청은 기다리지 않고 바로 실패한다. 느린 서비스 하나가 요청을 쌓아 게이트웨이 전체를 느리게 하지 않게 한다.
	MaxInFlight = 512
	// busyLogInterval 마다 한 번만 상한 도달을 남긴다.
	busyLogInterval = 10 * time.Second
)

var (
	// ErrNoHealthyInstance 는 보낼 수 있는 인스턴스가 없다는 뜻이다(503).
	ErrNoHealthyInstance = errors.New("no healthy instance")
	// ErrLookup 은 Eureka 조회가 실패했고 쓸 수 있는 마지막 답도 없다는 뜻이다(502).
	ErrLookup = errors.New("eureka lookup failed")
	// ErrBusy 는 쓸 수 있는 인스턴스가 모두 MaxInFlight 에 닿았다는 뜻이다(503).
	ErrBusy = errors.New("every instance is at its in-flight limit")
	// ErrNoOther 는 방금 실패한 인스턴스 말고는 시도할 곳이 없다는 뜻이다.
	ErrNoOther = errors.New("no other instance")
)

// LookupFunc 는 앱의 인스턴스 목록을 원격으로 조회한다. 스스로 제한 시간 안에 끝나야 한다.
type LookupFunc = func(ctx context.Context, app string) ([]eureka.Instance, error)

// Balancer 는 앱마다 조회 결과를 잠깐 기억하고 라운드 로빈으로 하나를 고른다.
type Balancer struct {
	lookup  LookupFunc
	policy  config.Upstream
	log     *slog.Logger
	metrics *metrics.Metrics

	// ponytail: 앱 전체에 잠금 하나. 잠근 채 I/O 를 하지 않는다. 경합이 측정되면 앱마다 나눈다.
	mu       sync.Mutex
	apps     map[string]*appState // 앱 이름은 라우팅 표에서만 오므로 크기가 정해져 있다
	inFlight map[string]int       // "ip:port" 마다 Pick 했고 아직 Release 하지 않은 수
	rejected map[string]bool      // 이미 로그를 남긴 거부 주소
	warnings []string             // 잠금을 푼 뒤 남길 로그. 막힌 출력이 다른 요청을 멈추지 않게 한다
}

type appState struct {
	instances   []eureka.Instance
	fetchedAt   time.Time
	failedAt    time.Time
	err         error
	staleLogged bool
	running     *lookup
	cursor      uint64
	quarantine  map[string]time.Time // "ip:port" 마다 다음 요청을 보내도 되는 시각. 연결에 성공해야 지운다
	busyLogged  time.Time
}

type lookup struct {
	startedAt time.Time
	done      chan struct{}
}

func NewBalancer(lookup LookupFunc, policy config.Upstream, log *slog.Logger, m *metrics.Metrics) *Balancer {
	return &Balancer{lookup: lookup, policy: policy, log: log, metrics: m, apps: map[string]*appState{}, inFlight: map[string]int{}, rejected: map[string]bool{}}
}

// Pick 은 app 의 인스턴스 하나를 "ip:port" 로 돌려주고 자리를 하나 잡는다. 성공하면 요청이 끝난 뒤 Release 를 한 번 불러야 한다.
// 캐시하는 것은 Eureka 의 답뿐이고, UP 과 정책, 격리, 상한은 매번 확인한다. 기다리는 동안 ctx 가 끝나면 ctx 의 오류를 돌려준다.
func (b *Balancer) Pick(ctx context.Context, app string) (string, error) {
	return b.PickOther(ctx, app, "")
}

// PickOther 는 Pick 과 같지만 failed 는 고르지 않는다. 연결 실패 뒤의 재시도에 쓴다.
func (b *Balancer) PickOther(ctx context.Context, app, failed string) (string, error) {
	b.mu.Lock()
	target, err := b.pick(ctx, app, failed)
	b.unlock(ctx)
	if failed != "" && err == nil {
		b.metrics.UpstreamRetry(app)
	}
	return target, err
}

// Release 는 Pick 이 잡은 자리를 돌려준다.
func (b *Balancer) Release(target string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.inFlight[target]--; b.inFlight[target] <= 0 {
		delete(b.inFlight, target)
	}
}

// ConnectFailed 는 target 에 연결하지 못했다고 알린다. quarantineTime 동안 app 의 후보에서 뺀다. ctx 는 로그에만 쓴다.
func (b *Balancer) ConnectFailed(ctx context.Context, app, target, reason string) {
	b.metrics.ConnectFailure(app, reason)
	b.mu.Lock()
	state := b.state(app)
	if time.Until(state.quarantine[target]) <= probeTime { // 새로 격리하거나 확인이 실패했을 때만 남긴다
		b.metrics.Quarantine(app)
		b.warnings = append(b.warnings, fmt.Sprintf("Excluding %s instance %s for %v: connection %s", app, target, quarantineTime, reason))
	}
	state.quarantine[target] = time.Now().Add(quarantineTime)
	b.unlock(ctx)
}

// Connected 는 target 에 연결했다고 알린다. 격리돼 있었으면 푼다.
func (b *Balancer) Connected(app, target string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.state(app).quarantine, target)
}

// unlock 은 잠금을 푼 뒤 쌓인 로그를 남긴다.
func (b *Balancer) unlock(ctx context.Context) {
	warnings := b.warnings
	b.warnings = nil
	b.mu.Unlock()
	for _, warning := range warnings {
		b.log.WarnContext(ctx, warning)
	}
}

func (b *Balancer) state(app string) *appState {
	state := b.apps[app]
	if state == nil {
		state = &appState{quarantine: map[string]time.Time{}}
		b.apps[app] = state
	}
	return state
}

// pick 은 b.mu 를 잡고 부른다.
func (b *Balancer) pick(ctx context.Context, app, failed string) (string, error) {
	state := b.state(app)
	if err := b.refresh(ctx, app, state); err != nil {
		return "", err
	}
	var targets []string
	for _, instance := range b.usable(app, state.instances) {
		targets = append(targets, net.JoinHostPort(instance.IPAddr, strconv.Itoa(instance.Port)))
	}
	if len(targets) == 0 {
		return "", fmt.Errorf("%w for %s", ErrNoHealthyInstance, app)
	}
	maps.DeleteFunc(state.quarantine, func(target string, until time.Time) bool {
		return !time.Now().Before(until) && !slices.Contains(targets, target) // Eureka 에서 사라졌다
	})
	reachable := state.reachable(targets)
	b.metrics.QuarantinedInstances(app, len(targets)-len(reachable))
	if len(reachable) > 0 { // 모두 격리됐으면 모두 쓴다. 잠깐의 장애가 격리 시간 내내 실패로 이어지지 않게 한다
		targets = reachable
	}
	targets = slices.DeleteFunc(targets, func(target string) bool { return target == failed })
	if len(targets) == 0 {
		return "", ErrNoOther
	}
	start := state.cursor
	state.cursor++
	for i := range uint64(len(targets)) {
		target := targets[(start+i)%uint64(len(targets))]
		if b.inFlight[target] < MaxInFlight {
			b.inFlight[target]++
			if until, ok := state.quarantine[target]; ok && !time.Now().Before(until) {
				state.quarantine[target] = time.Now().Add(probeTime) // 이 요청이 살아났는지 확인한다
			}
			return target, nil
		}
	}
	if time.Since(state.busyLogged) >= busyLogInterval {
		state.busyLogged = time.Now()
		b.warnings = append(b.warnings, fmt.Sprintf("Rejecting requests for %s: every instance has %d requests in flight", app, MaxInFlight))
	}
	return "", fmt.Errorf("%w for %s", ErrBusy, app)
}

// reachable 은 격리되지 않은 인스턴스만 돌려준다.
func (s *appState) reachable(targets []string) []string {
	var reachable []string
	for _, target := range targets {
		if !time.Now().Before(s.quarantine[target]) {
			reachable = append(reachable, target)
		}
	}
	return reachable
}

// refresh 는 state.instances 를 써도 되는 상태로 만든다. b.mu 를 잡고 부르며, 기다리는 동안만 놓는다.
func (b *Balancer) refresh(ctx context.Context, app string, state *appState) error {
	if time.Since(state.fetchedAt) < cacheTTL {
		return nil
	}
	hasFallback := time.Since(state.fetchedAt) <= maxStale
	if hasFallback && time.Since(state.failedAt) < cacheTTL {
		b.logStale(app, state) // 방금 실패했다. 요청마다 다시 조회하지 않는다.
		return nil
	}
	if state.running == nil {
		state.running = b.startLookup(app, state)
	}
	running := state.running
	if hasFallback {
		if err := b.wait(ctx, running, max(0, time.Until(running.startedAt.Add(lookupWait)))); err != nil {
			return err
		}
	}
	if time.Since(state.fetchedAt) > maxStale {
		if err := b.wait(ctx, running, -1); err != nil {
			return err
		}
	}
	switch age := time.Since(state.fetchedAt); {
	case age < cacheTTL:
		return nil
	case age <= maxStale:
		b.logStale(app, state)
		return nil
	}
	return fmt.Errorf("%w for %s: %w", ErrLookup, app, state.err)
}

// wait 는 조회가 끝나거나 limit 이 지날 때까지 기다린다. limit 이 음수면 끝까지 기다린다.
func (b *Balancer) wait(ctx context.Context, running *lookup, limit time.Duration) error {
	b.mu.Unlock()
	defer b.mu.Lock()
	var expired <-chan time.Time
	if limit >= 0 {
		timer := time.NewTimer(limit)
		defer timer.Stop()
		expired = timer.C
	}
	select {
	case <-running.done:
	case <-expired:
	case <-ctx.Done():
		return ctx.Err()
	}
	return nil
}

// startLookup 은 조회를 시작한다. 여러 요청이 함께 쓰므로 한 클라이언트의 ctx 로 취소되지 않는다.
func (b *Balancer) startLookup(app string, state *appState) *lookup {
	l := &lookup{startedAt: time.Now(), done: make(chan struct{})}
	go func() {
		instances, err := b.lookup(context.Background(), app)
		b.metrics.EurekaLookup(app, time.Since(l.startedAt), err == nil)
		b.mu.Lock()
		defer b.mu.Unlock()
		if err != nil {
			state.err, state.failedAt = err, time.Now()
		} else {
			state.instances, state.fetchedAt, state.staleLogged = instances, time.Now(), false
		}
		state.running = nil
		close(l.done)
	}()
	return l
}

func (b *Balancer) usable(app string, instances []eureka.Instance) []eureka.Instance {
	usable, rejected := make([]eureka.Instance, 0, len(instances)), 0
	for _, instance := range instances {
		if !healthy(instance) {
			continue
		}
		if allowed(b.policy, instance) {
			usable = append(usable, instance)
		} else {
			rejected++
			b.logRejected(app, instance)
		}
	}
	if rejected > 0 {
		b.metrics.RejectedInstances(app, rejected)
	}
	return usable
}

// logStale 은 다음 조회가 성공할 때까지 한 번만 남긴다.
func (b *Balancer) logStale(app string, state *appState) {
	if state.staleLogged {
		return
	}
	state.staleLogged = true
	reason := fmt.Sprintf("no answer within %v", lookupWait)
	if state.running == nil && state.err != nil {
		reason = state.err.Error()
	}
	b.warnings = append(b.warnings, fmt.Sprintf("Eureka lookup for %s failed (%s), using the last known instances for up to %v", app, reason, maxStale))
}

// logRejected 는 주소마다 한 번만 남긴다.
func (b *Balancer) logRejected(app string, instance eureka.Instance) {
	address := fmt.Sprintf("%s %s:%d", app, instance.IPAddr, instance.Port)
	if b.rejected[address] {
		return
	}
	if len(b.rejected) >= maxLoggedRejections {
		clear(b.rejected)
	}
	b.rejected[address] = true
	b.warnings = append(b.warnings, "Skipping instance outside the upstream policy: "+address)
}
