// Package upstream 은 요청을 보낼 인스턴스를 고른다. 동작은 gateway/src/proxy/load-balancer.service.ts 와 같다.
package upstream

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"sync"
	"time"

	"gateway-go/internal/config"
	"gateway-go/internal/eureka"
)

const (
	// cacheTTL 은 Eureka 자신의 응답 캐시(약 30초)보다 훨씬 짧아 정보가 거의 더 늦어지지 않는다.
	cacheTTL = 2 * time.Second
	// maxStale 은 Eureka 가 실패하거나 멈췄을 때 마지막 답을 대신 쓰는 한도다.
	maxStale = 30 * time.Second
	// lookupWait 를 넘기면 마지막 답을 쓰고 조회는 뒤에서 계속한다. 멈춘 Eureka 가 모든 요청을 붙잡지 않게 한다.
	lookupWait = 200 * time.Millisecond

	maxLoggedRejections = 1000
)

var (
	// ErrNoHealthyInstance 는 보낼 수 있는 인스턴스가 없다는 뜻이다(503).
	ErrNoHealthyInstance = errors.New("no healthy instance")
	// ErrLookup 은 Eureka 조회가 실패했고 쓸 수 있는 마지막 답도 없다는 뜻이다(502).
	ErrLookup = errors.New("eureka lookup failed")
)

// LookupFunc 는 앱의 인스턴스 목록을 원격으로 조회한다. 스스로 제한 시간 안에 끝나야 한다.
type LookupFunc = func(ctx context.Context, app string) ([]eureka.Instance, error)

// Balancer 는 앱마다 조회 결과를 잠깐 기억하고 라운드 로빈으로 하나를 고른다.
type Balancer struct {
	lookup LookupFunc
	policy config.Upstream
	log    *slog.Logger

	// ponytail: 앱 전체에 잠금 하나. 잠근 채 I/O 를 하지 않는다. 경합이 측정되면 앱마다 나눈다.
	mu       sync.Mutex
	apps     map[string]*appState // 앱 이름은 라우팅 표에서만 오므로 크기가 정해져 있다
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
}

type lookup struct {
	startedAt time.Time
	done      chan struct{}
}

func NewBalancer(lookup LookupFunc, policy config.Upstream, log *slog.Logger) *Balancer {
	return &Balancer{lookup: lookup, policy: policy, log: log, apps: map[string]*appState{}, rejected: map[string]bool{}}
}

// Pick 은 app 의 인스턴스 하나를 "ip:port" 로 돌려준다. 캐시하는 것은 Eureka 의 답뿐이고, UP 과 정책 검사는 매번 한다.
// 기다리는 동안 ctx 가 끝나면 ctx 의 오류를 돌려준다.
func (b *Balancer) Pick(ctx context.Context, app string) (string, error) {
	b.mu.Lock()
	target, err := b.pick(ctx, app)
	warnings := b.warnings
	b.warnings = nil
	b.mu.Unlock()
	for _, warning := range warnings {
		b.log.Warn(warning)
	}
	return target, err
}

// pick 은 b.mu 를 잡고 부른다.
func (b *Balancer) pick(ctx context.Context, app string) (string, error) {
	state := b.apps[app]
	if state == nil {
		state = &appState{}
		b.apps[app] = state
	}
	if err := b.refresh(ctx, app, state); err != nil {
		return "", err
	}
	usable := b.usable(app, state.instances)
	if len(usable) == 0 {
		return "", fmt.Errorf("%w for %s", ErrNoHealthyInstance, app)
	}
	instance := usable[state.cursor%uint64(len(usable))]
	state.cursor++
	return net.JoinHostPort(instance.IPAddr, strconv.Itoa(instance.Port)), nil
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
	usable := make([]eureka.Instance, 0, len(instances))
	for _, instance := range instances {
		if instance.Status != "UP" || instance.Port == 0 {
			continue
		}
		if allowed(b.policy, instance) {
			usable = append(usable, instance)
		} else {
			b.logRejected(app, instance)
		}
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
