package auth

import (
	"strings"
	"testing"
)

const uuid = "0f8fad5b-d9cb-469f-a165-70867728950e"

func TestPublicPathsMatch(t *testing.T) {
	entries := []string{
		"/pub", "/slash/",
		"POST /auth", "PATCH /auth", "POST /auth/signin",
		"POST /application/{expoId}",
		"GET /application/expos/{expoId}/my-applications",
		"POST /application/expos/{expoId}/my-applications/{type:STANDARD|TRAINING}/{applicationId}/cancellation",
	}
	public, err := CompilePublicPaths(entries)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, path string
		want         bool
	}{
		// 일반 항목: 메서드와 무관한 접두사
		{"GET", "/pub", true}, {"DELETE", "/pub/login", true}, {"GET", "/pubx", false}, {"GET", "/slash/x", true}, {"GET", "/slash", false},
		// 메서드 항목: 그 메서드와 그 경로만
		{"POST", "/auth", true}, {"PATCH", "/auth", true}, {"POST", "/auth/", true}, {"POST", "/auth//", false},
		{"DELETE", "/auth", false}, {"GET", "/auth", false}, {"PATCH", "/auth/signin", false}, {"POST", "/auth/withdraw", false},
		{"POST", "/authorized", false}, {"post", "/auth", false},
		// 자리표시자
		{"POST", "/application/12", true}, {"POST", "/application/" + uuid + "/", true}, {"POST", "/application/admin", false},
		{"GET", "/application/12", false}, {"POST", "/application", false}, {"POST", "/application/12/x", false},
		{"GET", "/application/expos/" + uuid + "/my-applications", true},
		{"POST", "/application/expos/1/my-applications/STANDARD/9/cancellation", true},
		{"POST", "/application/expos/1/my-applications/standard/9/cancellation", false},
		{"POST", "/application/expos/1/my-applications/ADMIN/9/cancellation", false},
		{"POST", "/application/..", false}, {"POST", "/application/%31", false}, {"POST", "/application/1%2Finternal", false},
		{"POST", "/application/1;b", false}, {"POST", "/application/", false}, {"POST", "/application/{expoId}", false},
	} {
		if got := public.Match(tc.method, tc.path); got != tc.want {
			t.Errorf("Match(%s %s) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestCompilePublicPathsValidation(t *testing.T) {
	for entry, want := range map[string]bool{
		"/auth": true, "/": true, "auth": true, "POST /auth": true, "DELETE /auth/signin": true,
		"POST /application/{expoId}": true, "GET /a/{x}/b/{y2}": true, "POST /a/{type:STANDARD|TRAINING}": true,
		"": false, "post /auth": false, "FETCH /auth": false, "POST  /auth": false, "POST /auth /x": false, "POST auth": false,
		"/auth ": false, "/a\u00a0b": false, "/a\vb": false, "POST /a\u00a0": false, "POST\t/auth": false,
		"/application/{expoId}": false, "POST /application/x{expoId}": false, "POST /application/{expo-id}": false,
		"POST /application/{}": false, "POST /application/{1a}": false, "POST /a/{type:}": false, "POST /a/{type:A||B}": false,
	} {
		if _, err := CompilePublicPaths([]string{entry}); (err == nil) != want {
			t.Errorf("CompilePublicPaths(%q) err = %v, want ok=%v", entry, err, want)
		}
	}
	// 오류에는 값이 아니라 순번만 싣는다.
	if _, err := CompilePublicPaths([]string{"/ok", "leaked value"}); err == nil || strings.Contains(err.Error(), "leaked") || !strings.Contains(err.Error(), "[1]") {
		t.Errorf("err = %v", err)
	}
}
