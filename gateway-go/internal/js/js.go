// Package js 는 NestJS 게이트웨이와 판정이 같아야 하는 JavaScript 규칙을 담는다.
package js

import (
	"net/netip"
	"strings"
)

// IsSpace 는 정규식 \s 와 String.prototype.trim() 이 공백으로 보는 문자인지 알린다.
// Go 의 \s 는 ASCII 만 보고, unicode.IsSpace 는 U+FEFF 를 빼므로 그대로 쓰면 차단 경로 판정이 달라진다.
func IsSpace(r rune) bool {
	return strings.ContainsRune("\t\n\v\f\r \u00a0\u1680\u2028\u2029\u202f\u205f\u3000\ufeff", r) || (r >= 0x2000 && r <= 0x200a)
}

// ValidURLHost 는 WHATWG URL(new URL)이 받는 호스트인지 알린다. IPv6 는 대괄호 없이 넘긴다.
// net/url 은 `<HOST>` 같은 값도 받는다. 숫자로 끝나는 호스트는 IPv4 로 해석되므로 점 네 자리만 받는다.
// `127.1` 같은 줄임은 WHATWG 가 받지만 Go 가 해석하지 못해 거부한다.
func ValidURLHost(host string) bool {
	if strings.Contains(host, ":") {
		addr, err := netip.ParseAddr(host)
		return err == nil && addr.Zone() == ""
	}
	if host == "" || strings.ContainsFunc(host, func(r rune) bool {
		return r <= ' ' || r == 0x7f || strings.ContainsRune(`#/<>?@[\]^|%`, r)
	}) {
		return false
	}
	labels := strings.Split(strings.TrimSuffix(host, "."), ".")
	last := strings.ToLower(labels[len(labels)-1])
	hex, isHex := strings.CutPrefix(last, "0x")
	if (last != "" && strings.Trim(last, "0123456789") == "") || (isHex && strings.Trim(hex, "0123456789abcdef") == "") {
		_, err := netip.ParseAddr(host)
		return err == nil
	}
	return true
}
