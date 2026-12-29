package js

import "testing"

func TestIsSpace(t *testing.T) {
	// Node 의 /\s/ 와 String.prototype.trim() 이 보는 공백. Go 의 \s 와 unicode.IsSpace 는 이 집합과 다르다.
	for _, r := range "\t\n\v\f\r \u00a0\u1680\u2000\u200a\u2028\u2029\u202f\u205f\u3000\ufeff" {
		if !IsSpace(r) {
			t.Errorf("IsSpace(%U) = false", r)
		}
	}
	for _, r := range "a/\x00\x7f\u0085\u200b" {
		if IsSpace(r) {
			t.Errorf("IsSpace(%U) = true", r)
		}
	}
}
