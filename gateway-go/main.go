// gateway-go 는 NestJS 게이트웨이(gateway/)와 같은 계약으로 요청을 받아 서비스로 보낸다.
package main

import (
	"context"
	"log/slog"
	"net"
	"os"
	"time"

	"gateway-go/internal/config"
	"gateway-go/internal/eureka"
	"gateway-go/internal/gateway"
)

// configTimeout 안에 Config 서버가 답하지 않으면 시작을 포기한다. 재시작은 컨테이너 런타임이 한다.
const configTimeout = 10 * time.Second

func main() {
	log := newLogger()
	if err := run(log); err != nil {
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
	log.Info("Gateway listening", "address", listener.Addr().String())
	// Eureka 등록과 정상 종료(#137)는 여기에 더한다.
	return gateway.NewServer(handler, log).Serve(listener)
}

// newLogger 는 한 줄에 JSON 객체 하나를 쓴다. 필드 이름은 다른 서비스와 같다.
func newLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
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
}
