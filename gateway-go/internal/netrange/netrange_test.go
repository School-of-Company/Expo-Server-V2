package netrange

import (
	"net/netip"
	"testing"
)

// 기댓값은 gateway/src/proxy/upstream-policy.ts 를 Node 26 에서 실행해 얻었다.
func TestParse(t *testing.T) {
	for entry, want := range map[string]bool{
		"10.0.0.0/8": true, "10.0.0.0/08": true, "10.0.0.1": true, "::/0": true, "::1": true,
		"::ffff:10.0.0.0/104": true, "1:2:3:4:5:6:7::": true, "10.1.2.3/8": true,
		"10.0.0.0/33": false, "10.0.0.0/0008": false, "010.0.0.1": false, "fe80::1%en0": false, "fe80::1%en0/64": false,
		"10.0.0/8": false, "/8": false, "10.0.0.0/": false, "10.0.0.0/8/8": false, " 10.0.0.1": false,
		"10.0.0.0/+8": false, "10.0.0.0/-1": false, "::1/129": false, "internal.example": false, "": false,
	} {
		if _, ok := Parse(entry); ok != want {
			t.Errorf("Parse(%q) = %v, want %v", entry, ok, want)
		}
	}
}

func TestContains(t *testing.T) {
	for _, tc := range []struct {
		entry, addr string
		want        bool
	}{
		{"10.0.0.0/8", "10.1.1.1", true},
		{"10.0.0.0/8", "11.0.0.1", false},
		{"10.1.2.3/8", "10.9.9.9", true},
		{"10.0.0.0/8", "::ffff:10.1.1.1", true},
		{"::ffff:10.0.0.0/104", "10.1.1.1", true},
		{"::ffff:0:0/90", "10.1.1.1", true},
		{"::/0", "10.1.1.1", true},
		{"0.0.0.0/0", "::1", false},
		{"0.0.0.0/0", "2001:db8::1", false},
		{"2001:db8::/32", "2001:db8:1::1", true},
	} {
		prefix, ok := Parse(tc.entry)
		if !ok {
			t.Fatalf("Parse(%q) failed", tc.entry)
		}
		if got := (Set{prefix}).Contains(netip.MustParseAddr(tc.addr)); got != tc.want {
			t.Errorf("%s contains %s = %v, want %v", tc.entry, tc.addr, got, tc.want)
		}
	}
	if (Set{}).Contains(netip.MustParseAddr("10.0.0.1")) {
		t.Error("빈 목록은 아무것도 포함하지 않아야 한다")
	}
}
