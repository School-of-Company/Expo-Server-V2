// Package js 는 NestJS 게이트웨이와 판정이 같아야 하는 JavaScript 규칙을 담는다.
package js

import "strings"

// IsSpace 는 정규식 \s 와 String.prototype.trim() 이 공백으로 보는 문자인지 알린다.
// Go 의 \s 는 ASCII 만 보고, unicode.IsSpace 는 U+FEFF 를 빼므로 그대로 쓰면 차단 경로 판정이 달라진다.
func IsSpace(r rune) bool {
	return strings.ContainsRune("\t\n\v\f\r \u00a0\u1680\u2028\u2029\u202f\u205f\u3000\ufeff", r) || (r >= 0x2000 && r <= 0x200a)
}
