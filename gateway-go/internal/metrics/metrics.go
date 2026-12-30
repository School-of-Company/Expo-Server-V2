// Package metrics 는 게이트웨이의 메트릭을 모으고 별도 포트로 연다. 이름, 라벨, 구간은 gateway/src/metrics/metrics.service.ts 와
// 같아야 한다. 알림과 대시보드가 이 이름을 쓴다.
//
// 라벨에는 종류가 정해진 값만 쓴다. 경로, 사용자, 토큰을 넣지 않는다. app 은 라우팅 표의 Eureka 앱 이름이다.
package metrics

import (
	"cmp"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// latencyBuckets 는 이 게이트웨이의 응답 시간이 몰린 구간을 촘촘하게 나눈다.
var latencyBuckets = []float64{
	0.0005, 0.001, 0.0025, 0.005, 0.01, 0.015, 0.02, 0.025, 0.03, 0.035, 0.04,
	0.05, 0.06, 0.075, 0.1, 0.15, 0.25, 0.5, 1, 2.5, 5, 10,
}

// Metrics 는 여러 고루틴에서 함께 쓸 수 있다.
type Metrics struct {
	registry *prometheus.Registry

	requests, lookupFailures, pollFailures, rejected, connectFailures, quarantines, retries *prometheus.CounterVec
	requestDuration, upstreamDuration, lookupDuration                                       *prometheus.HistogramVec
	healthy, quarantined                                                                    *prometheus.GaugeVec
}

func New() *Metrics {
	registry := prometheus.NewRegistry()
	registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	factory := promauto.With(registry)
	counter := func(name, help string, labels ...string) *prometheus.CounterVec {
		return factory.NewCounterVec(prometheus.CounterOpts{Name: name, Help: help}, labels)
	}
	histogram := func(name, help string, labels ...string) *prometheus.HistogramVec {
		return factory.NewHistogramVec(prometheus.HistogramOpts{Name: name, Help: help, Buckets: latencyBuckets}, labels)
	}
	gauge := func(name, help string, labels ...string) *prometheus.GaugeVec {
		return factory.NewGaugeVec(prometheus.GaugeOpts{Name: name, Help: help}, labels)
	}
	return &Metrics{
		registry:         registry,
		requests:         counter("gateway_http_requests_total", "HTTP requests handled by the gateway", "method", "status", "app"),
		requestDuration:  histogram("gateway_http_request_duration_seconds", "Total time the gateway took to answer a request, upstream included", "app", "status_class"),
		upstreamDuration: histogram("gateway_upstream_duration_seconds", "Time from handing the request to the proxy until the upstream response headers arrive", "app"),
		lookupDuration:   histogram("gateway_eureka_lookup_duration_seconds", "Eureka instance lookup time on the request path (cache hits not counted)", "app"),
		lookupFailures:   counter("gateway_eureka_lookup_failures_total", "Eureka instance lookups on the request path that failed", "app"),
		healthy:          gauge("gateway_upstream_healthy_instances", "Instances Eureka reports as UP per app (a Eureka status, not proof of reachability)", "app"),
		pollFailures:     counter("gateway_upstream_poll_failures_total", "Background Eureka polls that failed", "app"),
		rejected:         counter("gateway_upstream_rejected_instances_total", "Eureka instances skipped because their address or port is outside the upstream policy", "app"),
		connectFailures:  counter("gateway_upstream_connect_failures_total", "Connections to an upstream instance that could not be opened (reason: refused, timeout, unreachable)", "app", "reason"),
		quarantines:      counter("gateway_upstream_quarantines_total", "Times an instance was excluded from load balancing after a connection failure", "app"),
		quarantined:      gauge("gateway_upstream_quarantined_instances", "Instances currently excluded from load balancing after a connection failure (updated per request)", "app"),
		retries:          counter("gateway_upstream_retries_total", "Requests sent to another instance after the first one could not be connected to", "app"),
	}
}

// Request 는 끝난 요청 하나를 센다. app 이 비어 있으면 맞는 접두사가 없는 요청이다.
func (m *Metrics) Request(method string, status int, app string, took time.Duration) {
	switch method {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
	default:
		method = "OTHER" // 클라이언트가 정하는 값이라 종류를 묶는다
	}
	app = cmp.Or(app, "unmatched")
	m.requests.WithLabelValues(method, strconv.Itoa(status), app).Inc()
	m.requestDuration.WithLabelValues(app, strconv.Itoa(status/100)+"xx").Observe(took.Seconds())
}

// Upstream 은 요청을 넘긴 때부터 서비스의 응답 헤더가 온 때까지다. 응답이 온 요청만 센다.
func (m *Metrics) Upstream(app string, took time.Duration) {
	m.upstreamDuration.WithLabelValues(app).Observe(took.Seconds())
}

// EurekaLookup 은 요청 때문에 한 실제 조회만 센다. 캐시로 답한 요청과 PollInstances 의 조회는 세지 않는다.
func (m *Metrics) EurekaLookup(app string, took time.Duration, ok bool) {
	m.lookupDuration.WithLabelValues(app).Observe(took.Seconds())
	if !ok {
		m.lookupFailures.WithLabelValues(app).Inc()
	}
}

// HealthyInstances 와 PollFailure 는 upstream.PollInstances 만 부른다.
func (m *Metrics) HealthyInstances(app string, count int) {
	m.healthy.WithLabelValues(app).Set(float64(count))
}

// PollFailure 는 실패를 세고 마지막 개수를 지운다. 오래된 값보다 값이 없는 편이 낫다.
func (m *Metrics) PollFailure(app string) {
	m.healthy.DeleteLabelValues(app)
	m.pollFailures.WithLabelValues(app).Inc()
}

func (m *Metrics) RejectedInstances(app string, count int) {
	m.rejected.WithLabelValues(app).Add(float64(count))
}

func (m *Metrics) ConnectFailure(app, reason string) {
	m.connectFailures.WithLabelValues(app, reason).Inc()
}

func (m *Metrics) Quarantine(app string) { m.quarantines.WithLabelValues(app).Inc() }

func (m *Metrics) QuarantinedInstances(app string, count int) {
	m.quarantined.WithLabelValues(app).Set(float64(count))
}

func (m *Metrics) UpstreamRetry(app string) { m.retries.WithLabelValues(app).Inc() }

// Handler 는 `GET /metrics` 만 답한다. 나머지는 404 다.
func (m *Metrics) Handler() http.Handler {
	render := promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{ErrorHandling: promhttp.HTTPErrorOnError})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if path, _, _ := strings.Cut(r.RequestURI, "?"); r.Method != http.MethodGet || path != "/metrics" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		render.ServeHTTP(w, r)
	})
}

// Serve 는 Handler 를 따로 여는 포트에 띄우고 연 주소를 돌려준다. 공개 포트에 두지 않아야 게이트웨이를 거쳐 읽을 수 없다.
func (m *Metrics) Serve(host string, port int) (*http.Server, net.Addr, error) {
	network := "tcp"
	if addr, err := netip.ParseAddr(host); err == nil && addr.Is4() {
		network = "tcp4" // Go 는 0.0.0.0 을 IPv6 까지 연다
	}
	listener, err := net.Listen(network, net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, nil, err
	}
	// IdleTimeout 은 수집 간격(15초)보다 길어야 연결을 다시 쓴다.
	server := &http.Server{ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: time.Minute, Handler: m.Handler()}
	go func() { _ = server.Serve(listener) }()
	return server, listener.Addr(), nil
}
