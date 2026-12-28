package upstream

import (
	"testing"

	"gateway-go/internal/config"
	"gateway-go/internal/eureka"
	"gateway-go/internal/netrange"
)

func upstreamConfig(t *testing.T, min, max int, cidrs ...string) config.Upstream {
	t.Helper()
	cfg := config.Upstream{AllowedPorts: config.PortRange{Min: min, Max: max}}
	for _, cidr := range cidrs {
		prefix, ok := netrange.Parse(cidr)
		if !ok {
			t.Fatalf("잘못된 대역 %q", cidr)
		}
		cfg.AllowedCIDRs = append(cfg.AllowedCIDRs, prefix)
	}
	return cfg
}

// 기댓값은 gateway/src/proxy/upstream-policy.ts 를 Node 26 에서 실행해 얻었다.
func TestAllowed(t *testing.T) {
	open := upstreamConfig(t, 1, 65535)
	any4 := upstreamConfig(t, 1, 65535, "0.0.0.0/0", "::/0")
	narrow := upstreamConfig(t, 8000, 8999, "10.0.0.0/8", "2001:db8::/32")
	for _, tc := range []struct {
		name string
		cfg  config.Upstream
		ip   string
		port int
		want bool
	}{
		{"루프백은 기본 허용", open, "127.0.0.1", 80, true}, {"사설망", open, "10.0.0.1", 80, true}, {"IPv6 루프백", open, "::1", 80, true},
		{"0.0.0.1", open, "0.0.0.1", 80, true}, {"240/4", open, "240.0.0.1", 80, true}, {"fec0", open, "fec0::1", 80, true},
		{"미지정", open, "0.0.0.0", 80, false}, {"IPv6 미지정", open, "::", 80, false}, {"mapped 미지정", open, "::ffff:0.0.0.0", 80, false},
		{"메타데이터", open, "169.254.169.254", 80, false}, {"mapped 메타데이터", open, "::ffff:169.254.169.254", 80, false},
		{"mapped 16진", open, "::ffff:a9fe:a9fe", 80, false}, {"IPv6 링크 로컬", open, "fe80::1", 80, false}, {"febf", open, "febf::1", 80, false},
		{"멀티캐스트", open, "224.0.0.1", 80, false}, {"239", open, "239.1.1.1", 80, false}, {"IPv6 멀티캐스트", open, "ff02::1", 80, false},
		{"브로드캐스트", open, "255.255.255.255", 80, false}, {"mapped 브로드캐스트", open, "::ffff:255.255.255.255", 80, false},
		{"호스트 이름", open, "localhost", 80, false}, {"영역", open, "fe80::1%1", 80, false}, {"줄인 IPv4", open, "127.1", 80, false},
		{"경로 삽입", open, "10.0.0.1/x", 80, false}, {"빈 값", open, "", 80, false},
		{"정수가 아닌 포트", open, "10.0.0.1", eureka.InvalidPort, false}, {"포트 0", open, "10.0.0.1", 0, false}, {"큰 포트", open, "10.0.0.1", 65536, false},
		{"넓은 목록도 메타데이터는 못 연다", any4, "169.254.169.254", 80, false}, {"넓은 목록 mapped", any4, "::ffff:169.254.169.254", 80, false}, {"넓은 목록", any4, "8.8.8.8", 80, true},
		{"목록 안", narrow, "10.1.2.3", 8080, true}, {"목록 안 mapped", narrow, "::ffff:10.1.2.3", 8080, true}, {"목록 안 IPv6", narrow, "2001:db8::1", 8080, true},
		{"목록 밖", narrow, "192.168.0.1", 8080, false}, {"포트 아래", narrow, "10.1.2.3", 7999, false}, {"포트 위", narrow, "10.1.2.3", 9000, false},
	} {
		if got := allowed(tc.cfg, eureka.Instance{IPAddr: tc.ip, Port: tc.port}); got != tc.want {
			t.Errorf("%s: allowed(%s, %d) = %v, want %v", tc.name, tc.ip, tc.port, got, tc.want)
		}
	}
}
