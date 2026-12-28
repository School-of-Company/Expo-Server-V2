package request

import (
	"bufio"
	"errors"
	"net/http"
	"strings"
	"testing"
)

// 서버가 만드는 것과 같은 *http.Request 를 얻는다. httptest.NewRequest 는 일부 원문을 거부한다.
func read(t *testing.T, method, target string) *http.Request {
	t.Helper()
	r, err := http.ReadRequest(bufio.NewReader(strings.NewReader(method + " " + target + " HTTP/1.1\r\nHost: gw\r\n\r\n")))
	if err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	return r
}

func TestParseKeepsRawTarget(t *testing.T) {
	for _, tc := range []struct{ target, path, query string }{
		{"/forms/1", "/forms/1", ""},
		{"/forms/1?a=1&b=%zz&c;d=%20+x?y", "/forms/1", "?a=1&b=%zz&c;d=%20+x?y"},
		{"/forms/1?", "/forms/1", "?"},
		{"/a//b///c", "/a//b///c", ""},
		{"//evil/a", "//evil/a", ""},
		{"/a%2Fb%2f/%c3%a9;x=1", "/a%2Fb%2f/%c3%a9;x=1", ""},
		{`/a|b"<>^{}'`, `/a|b"<>^{}'`, ""},
		// Express 와 http-proxy 는 # 뒤를 버린다.
		{"/a#b?c", "/a", ""},
		{"/a?b#c", "/a", "?b"},
		// absolute-form 은 경로만 쓴다.
		{"http://evil.example/pub/a?x=1", "/pub/a", "?x=1"},
		{"http://evil.example", "/", ""},
		{"http://evil.example?x=1", "/", "?x=1"},
	} {
		v, err := Parse(read(t, "GET", tc.target))
		if err != nil {
			t.Errorf("Parse(%q): %v", tc.target, err)
			continue
		}
		if v.Path != tc.path || v.Query != tc.query {
			t.Errorf("Parse(%q) = %q %q, want %q %q", tc.target, v.Path, v.Query, tc.path, tc.query)
		}
	}
}

func TestParseRejectsUndecodablePath(t *testing.T) {
	// Go 의 URL 해석은 받아들이지만 decodeURIComponent 는 거부하는 값. NestJS 는 400 으로 답한다.
	for target, segment := range map[string]string{
		"/pub/%ff":              "%ff",
		"/pub/a/%c0%ae%c0%ae/x": "%c0%ae%c0%ae",
		"/pub/%ed%a0%80?q":      "%ed%a0%80",
	} {
		_, err := Parse(read(t, "GET", target))
		var decodeErr *DecodeError
		if !errors.As(err, &decodeErr) || decodeErr.Segment != segment {
			t.Errorf("Parse(%q) error = %v, want DecodeError(%q)", target, err, segment)
		}
	}
	if _, err := Parse(read(t, "GET", "/pub/a?q=%ff")); err != nil {
		t.Errorf("쿼리는 검사하지 않아야 한다: %v", err)
	}
	if _, err := Parse(read(t, "GET", "/pub/\xc3\xa9")); !errors.Is(err, ErrRawByte) {
		t.Errorf("인코딩하지 않은 비ASCII 바이트: err = %v, want ErrRawByte", err)
	}
}

func TestBlocked(t *testing.T) {
	for path, want := range map[string]bool{
		"/internal": true, "/a/internal/x": true, "/a/INTERNAL": true, "/a/%69nternal": true, "/a/%2569nternal": true,
		"/a/internal;v=1/x": true, "/a/%20internal%20": true, "/a/%EF%BB%BFinternal": true, "/a%2Finternal": true,
		`/a\internal`: true, "/a/%5Cinternal": true,
		"/a/..": true, "/a/./b": true, "/a/%2e%2e/b": true, "/a/%252e%252e/b": true, "/a%2F..%2Fb": true, "/a/..;x/b": true,
		"/a/%25zz": true, "/a/%25ff": true,
		"/": false, "/a/internals": false, "/a/my-internal": false, "/a/...": false, "/a/b.c": false, "/a//b": false,
		"/a/%00": false, "/a/x;internal": false,
	} {
		if got := Blocked(path); got != want {
			t.Errorf("Blocked(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestHasPrefix(t *testing.T) {
	for _, tc := range []struct {
		path, prefix string
		want         bool
	}{
		{"/auth", "/auth", true},
		{"/auth/login", "/auth", true},
		{"/authorized", "/auth", false},
		{"/anything", "/", true},
		{"/auth", "/auth/", false},
		{"/auth/x", "/auth/", true},
		{"/AUTH", "/auth", false},
	} {
		if got := HasPrefix(tc.path, tc.prefix); got != tc.want {
			t.Errorf("HasPrefix(%q, %q) = %v", tc.path, tc.prefix, got)
		}
	}
}
