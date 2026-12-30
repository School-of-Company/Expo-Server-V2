package metrics

import (
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func serve(t *testing.T, m *Metrics) string {
	t.Helper()
	server, addr, err := m.Serve("127.0.0.1", 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	return "http://" + addr.String()
}

func fetch(t *testing.T, method, url string) (int, string, http.Header) {
	t.Helper()
	req, _ := http.NewRequest(method, url, nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body), res.Header
}

// ---- metrics.service.spec.ts ----

func TestSeries(t *testing.T) {
	m := New()
	m.Request("GET", 200, "expo-form-server", 10*time.Millisecond)
	m.Request("GET", 200, "expo-form-server", 20*time.Millisecond)
	m.Request("GET", 502, "expo-form-server", 30*time.Millisecond)
	m.Request("FOO", 200, "gateway", time.Millisecond)
	m.Request("get", 499, "", time.Millisecond)
	m.Upstream("a", 20*time.Millisecond)
	m.EurekaLookup("a", time.Millisecond, true)
	m.EurekaLookup("a", time.Millisecond, false)
	m.HealthyInstances("a", 3)
	m.HealthyInstances("gone", 3)
	m.PollFailure("gone")
	m.RejectedInstances("a", 2)
	m.ConnectFailure("a", "refused")
	m.Quarantine("a")
	m.QuarantinedInstances("a", 1)
	m.UpstreamRetry("a")

	_, body, _ := fetch(t, "GET", serve(t, m)+"/metrics")
	lines := strings.Split(body, "\n")
	for _, want := range []string{
		`gateway_http_requests_total{app="expo-form-server",method="GET",status="200"} 2`,
		`gateway_http_requests_total{app="expo-form-server",method="GET",status="502"} 1`,
		`gateway_http_requests_total{app="gateway",method="OTHER",status="200"} 1`,
		`gateway_http_requests_total{app="unmatched",method="OTHER",status="499"} 1`,
		`gateway_http_request_duration_seconds_count{app="expo-form-server",status_class="2xx"} 2`,
		`gateway_http_request_duration_seconds_count{app="expo-form-server",status_class="5xx"} 1`,
		`gateway_http_request_duration_seconds_count{app="unmatched",status_class="4xx"} 1`,
		`gateway_upstream_duration_seconds_count{app="a"} 1`,
		`gateway_eureka_lookup_duration_seconds_count{app="a"} 2`,
		`gateway_eureka_lookup_failures_total{app="a"} 1`,
		`gateway_upstream_healthy_instances{app="a"} 3`,
		`gateway_upstream_poll_failures_total{app="gone"} 1`,
		`gateway_upstream_rejected_instances_total{app="a"} 2`,
		`gateway_upstream_connect_failures_total{app="a",reason="refused"} 1`,
		`gateway_upstream_quarantines_total{app="a"} 1`,
		`gateway_upstream_quarantined_instances{app="a"} 1`,
		`gateway_upstream_retries_total{app="a"} 1`,
	} {
		if !slices.Contains(lines, want) {
			t.Errorf("없는 시계열: %s", want)
		}
	}
	if strings.Contains(body, `gateway_upstream_healthy_instances{app="gone"}`) {
		t.Error("조회에 실패한 앱의 개수가 남아 있다")
	}
	// 대시보드의 CPU, 메모리 패널과 Go 런타임
	for _, want := range []string{"process_cpu_seconds_total ", "process_resident_memory_bytes ", "go_goroutines "} {
		if !strings.Contains(body, "\n"+want) {
			t.Errorf("없는 메트릭: %s", want)
		}
	}
	var buckets []string
	for _, line := range lines {
		if rest, ok := strings.CutPrefix(line, `gateway_upstream_duration_seconds_bucket{app="a",le="`); ok {
			le, _, _ := strings.Cut(rest, `"`)
			buckets = append(buckets, le)
		}
	}
	if got := strings.Join(buckets, " "); got != "0.0005 0.001 0.0025 0.005 0.01 0.015 0.02 0.025 0.03 0.035 0.04 0.05 0.06 0.075 0.1 0.15 0.25 0.5 1 2.5 5 10 +Inf" {
		t.Errorf("구간: %s", got)
	}
}

// ---- metrics.server.spec.ts ----

func TestServer(t *testing.T) {
	base := serve(t, New())
	for target, want := range map[string]int{"GET /metrics": 200, "GET /metrics?x=1": 200, "GET /": 404, "GET /health": 404, "GET /metrics/": 404, "POST /metrics": 404, "HEAD /metrics": 404} {
		method, path, _ := strings.Cut(target, " ")
		status, _, header := fetch(t, method, base+path)
		if status != want || (want == 200 && !strings.HasPrefix(header.Get("Content-Type"), "text/plain")) {
			t.Errorf("%s: %d %s", target, status, header.Get("Content-Type"))
		}
	}
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(base, "http://"))
	n, _ := strconv.Atoi(port)
	if _, _, err := New().Serve("127.0.0.1", n); err == nil {
		t.Error("쓰고 있는 포트인데 오류가 없다")
	}
}

// 0.0.0.0 은 Node 처럼 IPv4 만 연다. Go 의 기본은 IPv6 까지 연다.
func TestIPv4WildcardDoesNotOpenIPv6(t *testing.T) {
	server, addr, err := New().Serve("0.0.0.0", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	if server.ReadTimeout == 0 || server.WriteTimeout == 0 || server.IdleTimeout <= 15*time.Second { // 수집 간격 15초보다 길어야 연결을 다시 쓴다
		t.Errorf("제한 시간 %v %v %v", server.ReadTimeout, server.WriteTimeout, server.IdleTimeout)
	}
	if conn, err := net.Dial("tcp6", net.JoinHostPort("::1", strconv.Itoa(addr.(*net.TCPAddr).Port))); err == nil {
		conn.Close()
		t.Error("IPv6 로 열렸다")
	}
}
