// gateway-go 는 NestJS 게이트웨이(gateway/)와 같은 계약으로 요청을 받아 서비스로 보낸다.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	stdlog "log"
	"log/slog"
	"maps"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"slices"
	"syscall"
	"time"

	"gateway-go/internal/config"
	"gateway-go/internal/eureka"
	"gateway-go/internal/gateway"
	"gateway-go/internal/logging"
	"gateway-go/internal/metrics"
	"gateway-go/internal/redact"
	"gateway-go/internal/tracing"
	"gateway-go/internal/upstream"
)

// configTimeout 안에 Config 서버가 답하지 않으면 시작을 포기한다. 재시작은 컨테이너 런타임이 한다.
const configTimeout = 10 * time.Second

const flushTimeout = 2 * time.Second

func main() {
	log := setupLogger(os.Stdout)
	defer func() {
		if reason := recover(); reason != nil {
			log.Error(fmt.Sprintf("Gateway panicked: %v", reason), "module", "Bootstrap", "stack_trace", string(debug.Stack()))
			os.Exit(2)
		}
	}()
	err := run(log)
	if signalled, ok := errors.AsType[terminated](err); ok {
		die(signalled.signal)
	}
	if err != nil {
		log.Error("Gateway stopped: "+err.Error(), "module", "Bootstrap")
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	boot := log.With("module", "Bootstrap")
	tracingEnv, err := config.ReadTracingEnv(os.LookupEnv)
	if err != nil {
		return err
	}
	env, err := config.ReadEnv(os.LookupEnv)
	if err != nil {
		return err
	}
	metricsBind, err := config.ReadMetricsEnv(os.LookupEnv)
	if err != nil {
		return err
	}
	tracer, err := tracing.Start(tracingEnv, log)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), configTimeout)
	defer cancel()
	cfg, err := config.Fetch(ctx, env)
	if err != nil {
		return err
	}
	registry, err := eureka.New(cfg.Eureka.ServiceURLs, cfg.Eureka.RequestTimeout)
	if err != nil {
		return err
	}
	telemetry := gateway.Telemetry{Metrics: metrics.New(), Tracer: tracer, AccessLog: config.ReadAccessLogEnabled(os.LookupEnv)}
	handler, err := gateway.New(cfg, registry.Instances, log, telemetry)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", ":"+config.ListenPort(os.Getenv("PORT"), cfg.Port))
	if err != nil {
		return err
	}
	hostName, ipAddr, err := config.ReadInstanceEnv(os.LookupEnv)
	if err != nil {
		return err
	}
	// 메트릭 포트는 닫지 않는다. 요청을 마무리하는 동안에도 읽을 수 있고, 프로세스가 끝나면 함께 닫힌다.
	metadata := startMetrics(telemetry.Metrics, metricsBind, ipAddr, boot)
	self := eureka.Self{HostName: hostName, IPAddr: ipAddr, Port: listener.Addr().(*net.TCPAddr).Port, Metadata: metadata}
	registration := registry.Registration(self, cfg.Eureka.Heartbeat, cfg.Eureka.Lease, log.With("module", "Eureka"))

	// 첫 신호만 읽는다. 그 뒤의 신호는 채널에 쌓이기만 하므로 종료를 앞당기지 않는다.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	stopping, stop := context.WithCancelCause(context.Background())
	go func() { stop(terminated{(<-signals).(syscall.Signal)}) }()

	// 등록하지 못하면 시작하지 않는다. 그동안 온 연결은 커널이 잡아 두었다가 Serve 가 받는다.
	if err := registration.Start(stopping); err != nil {
		if stopping.Err() != nil {
			return context.Cause(stopping)
		}
		return err
	}
	go upstream.PollInstances(context.Background(), registry.Instances, slices.Compact(slices.Sorted(maps.Values(cfg.Prefixes))), log.With("module", "Poller"), telemetry.Metrics)

	var stoppedAt time.Time
	deregistered := make(chan struct{})
	go func() {
		<-stopping.Done()
		stoppedAt = time.Now()
		registration.Stop() // 요청을 마무리하는 동안 함께 진행한다. 느려도 요청을 처리할 시간이 줄지 않는다
		close(deregistered)
	}()
	boot.Info("Gateway listening", "address", listener.Addr().String())
	err = gateway.Serve(gateway.NewServer(handler, log), listener, stopping.Done(), log.With("module", "Server"))
	stop(err) // 신호 없이 서버가 멈췄을 때도 등록을 지운다
	<-deregistered
	flush(tracer, stoppedAt.Add(gateway.ShutdownDeadline))
	return context.Cause(stopping)
}

// flush 는 남은 span 을 내보낸다. 종료 시간을 다 썼으면 버린다. 답이 없는 수집기가 종료를 flushTimeout 넘게 늦추지 못한다.
func flush(tracer *tracing.Tracer, deadline time.Time) {
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	ctx, cancel = context.WithTimeout(ctx, flushTimeout)
	defer cancel()
	_ = tracer.Shutdown(ctx) // 실패는 tracing 이 남긴다
}

// terminated 는 신호를 받아 정상적으로 끝났다는 뜻이다.
type terminated struct{ signal syscall.Signal }

func (t terminated) Error() string { return "terminated by " + t.signal.String() }

// die 는 받은 신호로 프로세스를 끝낸다. 종료 코드가 NestJS 와 같다(SIGTERM 이면 143). 컨테이너의 PID 1 은 자신에게 보낸 신호로
// 죽지 않으므로 0 으로 끝낸다.
func die(sig syscall.Signal) {
	if os.Getpid() != 1 {
		signal.Reset(sig)
		_ = syscall.Kill(os.Getpid(), sig)
		time.Sleep(time.Second) // 신호가 전달될 시간
	}
	os.Exit(0)
}

// setupLogger 는 로그를 준비한다. 다른 무엇보다 먼저 불러야 시작 실패도 JSON 으로 남는다.
func setupLogger(out io.Writer) *slog.Logger {
	home, _ := os.UserHomeDir()
	env := config.ReadLogEnv(os.LookupEnv, filepath.Join(home, ".expo", "logs"))
	var mirrorErr error
	if env.Dir != "" {
		if mirrored, err := logging.Mirror(out, env.Dir); err != nil {
			mirrorErr = err
		} else {
			out = mirrored
		}
	}
	log := logging.New(out, env.Level)
	slog.SetDefault(log)
	stdlog.SetOutput(redact.Logger(log).Writer()) // net/http 의 Transport 가 표준 log 를 쓴다
	if mirrorErr != nil {
		log.Warn("Log file is not available; writing to stdout only: "+mirrorErr.Error(), "module", "Bootstrap")
	}
	return log
}

// startMetrics 는 메트릭 포트를 연다. 열지 못해도 게이트웨이는 계속 시작한다. 열었을 때만 Eureka 에 실을 값을 돌려준다.
func startMetrics(m *metrics.Metrics, bind *config.MetricsBind, ipAddr string, log *slog.Logger) map[string]string {
	if bind == nil {
		return nil
	}
	_, addr, err := m.Serve(bind.Host, bind.Port)
	if err != nil {
		log.Error("Metrics server failed to start; continuing without it: " + err.Error())
		return nil
	}
	log.Info("Metrics listening on " + addr.String())
	return eureka.PrometheusMetadata(bind.Host, bind.Port, ipAddr)
}
