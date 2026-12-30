package gateway

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"net/netip"
	"strings"

	"gateway-go/internal/netrange"
)

// clientIP 는 요청 제한이 세는 주소다. X-Forwarded-For 를 오른쪽부터 읽고 믿는 프록시가 적은 값만 따라간다. 클라이언트가 적은 값은
// 그 왼쪽에 있어서 위조해도 쓰이지 않는다. 앞에 있는 프록시의 수는 세지 않는다. 경로마다 달라서 위조한 값을 믿게 된다.
func clientIP(r *http.Request, trusted netrange.Set, bffToken string) string {
	rest := strings.Join(r.Header["X-Forwarded-For"], ",")
	previous := func() string {
		for rest != "" {
			i := strings.LastIndexByte(rest, ',')
			entry := strings.TrimSpace(rest[i+1:])
			rest = rest[:max(i, 0)]
			if entry != "" {
				return entry
			}
		}
		return ""
	}

	ip, _ := splitAddress(r.RemoteAddr)
	for isTrustedProxy(ip, trusted) {
		entry := previous()
		if entry == "" {
			break
		}
		ip = entry
	}
	// BFF 는 고정 IP 가 없어 trustedProxies 에 적을 수 없다. 토큰이 맞으면 BFF 가 알려 준 사용자 IP 를 센다.
	if isBFF(r, bffToken) {
		if entry := previous(); isPlainIP(entry) {
			ip = entry
		}
	}
	return subnet(ip)
}

func isTrustedProxy(ip string, trusted netrange.Set) bool {
	addr, err := netip.ParseAddr(ip)
	return err == nil && (addr.IsLoopback() || trusted.Contains(addr))
}

// isPlainIP 가 IPv4-mapped IPv6 를 빼는 이유는 subnet 이 /64 로 묶으면 IPv4 전체가 한도 하나를 쓰기 때문이다.
func isPlainIP(ip string) bool {
	addr, err := netip.ParseAddr(ip)
	return err == nil && addr.Zone() == "" && !strings.HasPrefix(addr.String(), "::ffff:")
}

// isBFF 는 두 값을 해시한 뒤 비교한다. 길이가 달라도 걸리는 시간이 같다.
func isBFF(r *http.Request, token string) bool {
	values := r.Header["X-Bff-Token"]
	if token == "" || len(values) != 1 {
		return false
	}
	got, want := sha256.Sum256([]byte(values[0])), sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(got[:], want[:]) == 1
}

// subnet 은 IPv6 를 /64 로 묶는다. 사용자 한 명이 /64 를 통째로 쓰므로 주소마다 세면 한도를 피할 수 있다.
func subnet(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	addr = addr.Unmap().WithZone("")
	if addr.Is4() || addr.IsLoopback() {
		return addr.String()
	}
	prefix, _ := addr.Prefix(64)
	return prefix.String()
}
