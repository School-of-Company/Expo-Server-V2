package eureka

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"gateway-go/internal/redact"
)

// AppName 은 게이트웨이 자신의 Eureka 앱 이름이다. 설정으로 바꾸지 않는다.
const AppName = "expo-gateway"

// deregisterTimeout 은 해제 전체의 제한 시간이다. 게이트웨이의 종료 마감(8초)보다 짧아야 종료를 늦추지 않는다.
const deregisterTimeout = 7 * time.Second

// Self 는 Eureka 에 알릴 이 게이트웨이의 주소다.
type Self struct {
	HostName, IPAddr string
	Port             int
	// Metadata 는 등록에 함께 싣는 값이다. nil 이면 비어 있다.
	Metadata map[string]string
}

// PrometheusMetadata 는 메트릭을 host:port 에 열었을 때 Prometheus 가 이 게이트웨이를 찾는 데 쓰는 값이다. Prometheus 는 ipAddr 로
// 접속하므로, 그 주소로 닿을 수 없거나 포트를 알 수 없으면(0) nil 이다.
func PrometheusMetadata(host string, port int, ipAddr string) map[string]string {
	ip, err := netip.ParseAddr(ipAddr)
	reachable := host == ipAddr || (err == nil && ((host == "0.0.0.0" && ip.Is4()) || host == "::"))
	if port == 0 || !reachable {
		return nil
	}
	return map[string]string{"prometheus.scrape": "true", "prometheus.port": strconv.Itoa(port), "prometheus.path": "/metrics"}
}

// Registration 은 이 게이트웨이의 등록 하나를 등록, 갱신, 해제한다. 동작은 @school-of-company/nestjs-eureka 와 같다.
// Start 와 Stop 은 한 번씩, 차례로 부른다.
type Registration struct {
	client          *Client
	self            Self
	interval, lease time.Duration
	log             *slog.Logger

	cancel context.CancelFunc
	done   chan struct{}
	// owed 는 어느 서버엔가 등록됐을 수 있다는 뜻이다. 답을 받지 못한 등록도 서버에는 적용됐을 수 있다.
	owed bool
}

// Registration 은 interval 마다 갱신하고 lease 동안 갱신이 없으면 지워지는 등록을 만든다. Start 전에는 아무것도 보내지 않는다.
func (c *Client) Registration(self Self, interval, lease time.Duration, log *slog.Logger) *Registration {
	return &Registration{client: c, self: self, interval: interval, lease: lease, log: log, done: make(chan struct{})}
}

// Start 는 등록하고 뒤에서 갱신을 시작한다. 등록하지 못하면 남았을 수 있는 등록을 지우고 오류를 돌려준다. 다시 시도하지 않는다.
func (r *Registration) Start(ctx context.Context) error {
	if err := r.register(ctx); err != nil {
		if r.owed {
			r.deregister("after a failed initial registration")
		}
		return err
	}
	ctx, r.cancel = context.WithCancel(context.WithoutCancel(ctx))
	go r.heartbeat(ctx)
	return nil
}

// Stop 은 진행 중인 호출을 취소하고 등록을 지운다. 지우지 못하면 로그만 남긴다. 최대 deregisterTimeout 이 걸린다.
func (r *Registration) Stop() {
	r.cancel()
	<-r.done
	r.deregister("during shutdown")
}

// heartbeat 는 앞의 갱신이 끝난 뒤 interval 을 쉬고 다시 갱신한다. 실패해도 간격을 바꾸지 않는다.
func (r *Registration) heartbeat(ctx context.Context) {
	defer close(r.done)
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(r.interval):
		}
		known, err := r.renew(ctx)
		if err == nil && !known {
			r.log.Warn("Eureka heartbeat returned 404 (instance not found); re-registering")
			if err = r.register(ctx); err != nil && ctx.Err() == nil {
				r.log.Error("Eureka re-registration after 404 failed: " + err.Error())
			}
			continue
		}
		if err != nil && ctx.Err() == nil {
			r.log.Warn("Eureka heartbeat failed: " + err.Error())
		}
	}
}

func (r *Registration) register(ctx context.Context) error {
	enabled := func(port int) map[string]any { return map[string]any{"$": port, "@enabled": port != 0} }
	metadata := r.self.Metadata
	if metadata == nil {
		metadata = map[string]string{} // null 이 아니라 {} 로 보낸다
	}
	body, err := json.Marshal(map[string]any{"instance": map[string]any{
		"instanceId":         r.id(),
		"hostName":           r.self.HostName,
		"app":                strings.ToUpper(AppName),
		"ipAddr":             r.self.IPAddr,
		"status":             "UP",
		"port":               enabled(r.self.Port),
		"securePort":         enabled(0),
		"vipAddress":         AppName,
		"secureVipAddress":   AppName,
		"dataCenterInfo":     map[string]string{"@class": "com.netflix.appinfo.InstanceInfo$DefaultDataCenterInfo", "name": "MyOwn"},
		"leaseInfo":          map[string]int{"renewalIntervalInSecs": int(r.interval.Seconds()), "durationInSecs": int(r.lease.Seconds())},
		"metadata":           metadata,
		"lastDirtyTimestamp": time.Now().UnixMilli(),
	}})
	if err != nil {
		return err
	}
	return r.client.failover(ctx, func(s server) error {
		status, err := r.client.call(ctx, s, http.MethodPost, appPath(AppName), body)
		if err != nil || status >= 500 || status/100 == 2 {
			r.owed = true
		}
		if err == nil && status/100 != 2 {
			err = statusError("register", status)
		}
		return err
	})
}

// renew 는 Eureka 가 이 등록을 아는지 돌려준다.
func (r *Registration) renew(ctx context.Context) (known bool, err error) {
	err = r.client.failover(ctx, func(s server) error {
		status, err := r.client.call(ctx, s, http.MethodPut, r.path(), nil)
		if err == nil && status != http.StatusOK && status != http.StatusNotFound {
			err = statusError("renew", status)
		}
		known = status == http.StatusOK
		return err
	})
	return known, err
}

// deregister 는 모든 서버에 동시에 한 번씩 보낸다. 한 서버의 답으로는 다른 서버에 등록이 남았는지 알 수 없다.
func (r *Registration) deregister(when string) {
	ctx, cancel := context.WithTimeout(context.Background(), deregisterTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for _, s := range r.client.servers {
		wg.Go(func() {
			status, err := r.client.call(ctx, s, http.MethodDelete, r.path(), nil)
			if err == nil && status/100 != 2 && status != http.StatusNotFound {
				err = statusError("deregister", status)
			}
			if err != nil {
				r.log.Warn("Eureka deregister failed " + when + ": " + err.Error())
			}
		})
	}
	wg.Wait()
}

func (r *Registration) id() string {
	return fmt.Sprintf("%s:%s:%d", r.self.HostName, AppName, r.self.Port)
}

func (r *Registration) path() string {
	return appPath(AppName) + "/" + strings.ReplaceAll(url.QueryEscape(r.id()), "+", "%20")
}

// call 은 응답 본문을 읽지 않고 상태 코드만 돌려준다.
func (c *Client) call(ctx context.Context, s server, method, path string, body []byte) (int, error) {
	req, err := c.request(ctx, s, method, path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("Could not reach Eureka at %s: %w", s.base, redact.Error(err))
	}
	res.Body.Close()
	return res.StatusCode, nil
}

// statusError 는 5xx 만 다음 서버로 넘어갈 수 있는 실패로 만든다.
func statusError(operation string, status int) error {
	err := fmt.Errorf("Eureka %s request failed with status %d", operation, status)
	if status < 500 {
		return definitiveError{err}
	}
	return err
}
