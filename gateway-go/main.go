// gateway-go 는 NestJS 게이트웨이(gateway/)와 같은 계약으로 요청을 받아 서비스로 보낸다.
package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gateway-go/internal/config"
	"gateway-go/internal/eureka"
	"gateway-go/internal/gateway"
)

// configTimeout 안에 Config 서버가 답하지 않으면 시작을 포기한다. 재시작은 컨테이너 런타임이 한다.
const configTimeout = 10 * time.Second

func main() {
	log := setupLogger(os.Stdout)
	err := run(log)
	if signalled, ok := errors.AsType[terminated](err); ok {
		die(signalled.signal)
	}
	if err != nil {
		log.Error("Gateway stopped", "error", err.Error())
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	env, err := config.ReadEnv(os.LookupEnv)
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
	handler, err := gateway.New(cfg, registry.Instances, log)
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
	self := eureka.Self{HostName: hostName, IPAddr: ipAddr, Port: listener.Addr().(*net.TCPAddr).Port}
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
	deregistered := make(chan struct{})
	go func() {
		<-stopping.Done()
		registration.Stop() // 요청을 마무리하는 동안 함께 진행한다. 느려도 요청을 처리할 시간이 줄지 않는다
		close(deregistered)
	}()
	log.Info("Gateway listening", "address", listener.Addr().String())
	err = gateway.Serve(gateway.NewServer(handler, log), listener, stopping.Done(), log)
	stop(err) // 신호 없이 서버가 멈췄을 때도 등록을 지운다
	<-deregistered
	return context.Cause(stopping)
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

// setupLogger 는 한 줄에 JSON 객체 하나를 쓴다. 필드 이름은 다른 서비스와 같다.
func setupLogger(out io.Writer) *slog.Logger {
	log := slog.New(slog.NewJSONHandler(out, &slog.HandlerOptions{
		ReplaceAttr: func(groups []string, attr slog.Attr) slog.Attr {
			switch {
			case len(groups) > 0:
			case attr.Key == slog.TimeKey:
				attr.Key = "@timestamp"
			case attr.Key == slog.MessageKey:
				attr.Key = "message"
			}
			return attr
		},
	})).With("service", "expo-gateway")
	slog.SetDefault(log) // 표준 log 패키지도 이 형식으로 쓴다. net/http 의 Transport 가 표준 log 를 쓴다
	return log
}
