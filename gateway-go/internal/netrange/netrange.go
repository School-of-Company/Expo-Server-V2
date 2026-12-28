// Package netrange 는 설정에 적힌 "IP" 또는 "IP/prefix" 목록을 다룬다.
package netrange

import (
	"net/netip"
	"strconv"
	"strings"
)

// Set 은 IP 대역 목록이다. Parse 가 만든 대역만 넣는다.
type Set []netip.Prefix

// Parse 는 "IP" 또는 "IP/prefix" 를 읽는다. IPv4 와 IPv4-mapped IPv6 를 같은 주소로 비교하도록
// 모든 대역을 IPv6 형태로 바꿔 둔다(Node 의 BlockList 와 같은 결과).
func Parse(entry string) (netip.Prefix, bool) {
	host, bits, hasBits := strings.Cut(entry, "/")
	addr, err := netip.ParseAddr(host)
	if err != nil || addr.Zone() != "" {
		return netip.Prefix{}, false
	}
	n := addr.BitLen()
	if hasBits {
		// netip.ParsePrefix 는 "/08" 을 거부하지만 NestJS 는 받아들인다.
		v, err := strconv.ParseUint(bits, 10, 8)
		if err != nil || len(bits) > 3 || int(v) > n {
			return netip.Prefix{}, false
		}
		n = int(v)
	}
	if addr.Is4() {
		n += 96
	}
	return netip.PrefixFrom(netip.AddrFrom16(addr.As16()), n), true
}

// Contains 는 addr 이 목록의 한 대역에 들어가는지 알린다.
func (s Set) Contains(addr netip.Addr) bool {
	addr = netip.AddrFrom16(addr.As16())
	for _, prefix := range s {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}
