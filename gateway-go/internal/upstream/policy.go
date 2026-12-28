package upstream

import (
	"net/netip"

	"gateway-go/internal/config"
	"gateway-go/internal/eureka"
)

var broadcast = netip.AddrFrom4([4]byte{255, 255, 255, 255})

// allowed 는 이 인스턴스로 요청을 보내도 되는지 정한다. Eureka 는 누가 UP 인지 알려 줄 뿐이고, 어디로 보내도 되는지는
// 여기서 정한다. 주소는 IP 리터럴이어야 한다. 미지정, 링크 로컬(클라우드 메타데이터 169.254.169.254), 멀티캐스트,
// 브로드캐스트는 설정과 관계없이 막는다. IPv4-mapped IPv6 로 적어도 같다.
func allowed(cfg config.Upstream, instance eureka.Instance) bool {
	addr, err := netip.ParseAddr(instance.IPAddr)
	if err != nil || addr.Zone() != "" || instance.Port < cfg.AllowedPorts.Min || instance.Port > cfg.AllowedPorts.Max {
		return false
	}
	addr = addr.Unmap()
	if addr.IsUnspecified() || addr.IsLinkLocalUnicast() || addr.IsMulticast() || addr == broadcast {
		return false
	}
	return cfg.AllowedCIDRs == nil || cfg.AllowedCIDRs.Contains(addr)
}
