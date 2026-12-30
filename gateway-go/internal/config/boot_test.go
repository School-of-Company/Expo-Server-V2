package config

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestReadEnv(t *testing.T) {
	for name, tc := range map[string]struct {
		env  map[string]string
		want Env
		ok   bool
	}{
		"PROFILE":            {map[string]string{"CONFIG_SERVER_URL": "http://c", "PROFILE": "prod", "NODE_ENV": "x"}, Env{ConfigServerURL: "http://c", Profile: "prod"}, true},
		"NODE_ENV 로 대체":      {map[string]string{"CONFIG_SERVER_URL": "http://c", "NODE_ENV": "production"}, Env{ConfigServerURL: "http://c", Profile: "production"}, true},
		"비밀번호":               {map[string]string{"CONFIG_SERVER_URL": "http://c", "PROFILE": "p", "CONFIG_SERVER_PASSWORD": "pw"}, Env{ConfigServerURL: "http://c", Profile: "p", ConfigServerPassword: "pw"}, true},
		"URL 없음":             {map[string]string{"PROFILE": "p"}, Env{}, false},
		"프로필 없음":             {map[string]string{"CONFIG_SERVER_URL": "http://c"}, Env{}, false},
		"빈 PROFILE 은 대체 안 함": {map[string]string{"CONFIG_SERVER_URL": "http://c", "PROFILE": "", "NODE_ENV": "x"}, Env{}, false},
	} {
		got, err := ReadEnv(func(key string) (string, bool) { v, ok := tc.env[key]; return v, ok })
		if got != tc.want || (err == nil) != tc.ok {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

func TestListenPort(t *testing.T) {
	for _, tc := range []struct {
		env    string
		config float64
		want   string
	}{
		{"4000", 3100, "4000"}, {" 4000 ", 0, "4000"}, {"", 3100, "3100"}, {"", 0, "3000"}, {"0", 3100, "3100"}, {"abc", 0, "3000"},
		// 숫자지만 포트가 아닌 값은 다른 포트로 바꾸지 않는다. net.Listen 이 거부해야 한다.
		{"4000.5", 3100, "4000.5"}, {"99999999999999999999", 3100, "100000000000000000000"}, {"-1", 3100, "-1"}, {"4e3", 3100, "4000"},
		{"nan", 3100, "3100"}, {"NaN", 0, "3000"},
	} {
		if got := ListenPort(tc.env, tc.config); got != tc.want {
			t.Errorf("ListenPort(%q, %v) = %s, want %s", tc.env, tc.config, got, tc.want)
		}
	}
}

func TestFetch(t *testing.T) {
	var path, user, password string
	var hasAuth bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		user, password, hasAuth = r.BasicAuth()
		_, _ = w.Write([]byte("{" + base + "}"))
	}))
	defer server.Close()

	cfg, err := Fetch(t.Context(), Env{ConfigServerURL: server.URL + "//", Profile: "dev"})
	if err != nil || cfg.JWTPublicKey != "pem" || path != "/configs/gateway/dev" || hasAuth {
		t.Errorf("Fetch: %+v, %v, path %q, auth %v", cfg, err, path, hasAuth)
	}
	if _, err := Fetch(t.Context(), Env{ConfigServerURL: server.URL, Profile: "dev", ConfigServerPassword: "pw"}); err != nil || user != "gateway" || password != "pw" {
		t.Errorf("Basic 인증: %q %q %v", user, password, err)
	}
}

func TestFetchFailures(t *testing.T) {
	status, body := 200, ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	closed := httptest.NewServer(nil)
	closed.Close()
	defer server.Close()

	env := Env{ConfigServerURL: server.URL, Profile: "dev", ConfigServerPassword: "secret-pw"}
	for name, set := range map[string]func(){
		"404":           func() { status, body = 404, "leaked-body" },
		"401":           func() { status, body = 401, "leaked-body" },
		"503":           func() { status, body = 503, "leaked-body" },
		"JSON 아님":       func() { status, body = 200, "leaked-body" },
		"형식 오류":         func() { status, body = 200, `{"jwt":{"publicKey":"leaked-body"}}` },
		"연결 거부":         func() { env.ConfigServerURL = closed.URL },
		"URL 에 비밀번호":    func() { env.ConfigServerURL = strings.Replace(server.URL, "http://", "http://u:secret-pw@", 1) },
		"scheme 없는 URL": func() { env.ConfigServerURL = "user:secret-pw@config.example" },
		"host 없는 URL":   func() { env.ConfigServerURL = "http:secret-pw@config.example" },
		"URL 오류":        func() { env.ConfigServerURL = "http://u:secret-pw@bad host" },
	} {
		env.ConfigServerURL = server.URL
		set()
		_, err := Fetch(t.Context(), env)
		if err == nil || strings.Contains(err.Error(), "leaked-body") || strings.Contains(err.Error(), "secret-pw") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// 응답 헤더를 안 보내는 경우와 본문 중간에 멈추는 경우 모두 제한 시간에 끝나야 한다.
func TestFetchTimesOut(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"무응답": func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
		"본문 중간 정지": func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"jwt":`))
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
		},
	} {
		server := httptest.NewServer(handler)
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		start := time.Now()
		_, err := Fetch(ctx, Env{ConfigServerURL: server.URL, Profile: "dev"})
		if err == nil || time.Since(start) > 2*time.Second {
			t.Errorf("%s: err = %v, %v 걸림", name, err, time.Since(start))
		}
		cancel()
		server.Close()
	}
}

// Node 의 fetch 와 같다. 20번까지 따라가고, 다른 origin 으로 간 뒤에는 비밀번호를 보내지 않는다.
func TestFetchRedirects(t *testing.T) {
	var seen []string
	serve := func(name string, redirect func(path string) string) *httptest.Server {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _, hasAuth := r.BasicAuth()
			seen = append(seen, fmt.Sprintf("%s%s %v", name, r.URL.Path, hasAuth))
			if to := redirect(r.URL.Path); to != "" {
				http.Redirect(w, r, to, http.StatusFound)
				return
			}
			_, _ = w.Write([]byte("{" + base + "}"))
		}))
		t.Cleanup(server.Close)
		return server
	}
	var a, b *httptest.Server
	const first = "/configs/gateway/dev"
	start, hops := "", 0
	a = serve("a", func(path string) string {
		if path == first {
			return start
		}
		if hops > 1 {
			hops--
			return "/again"
		}
		return ""
	})
	b = serve("b", func(path string) string {
		if path == "/back" {
			return a.URL + "/end"
		}
		return ""
	})
	fetch := func(to string, n int) error {
		seen, start, hops = nil, to, n
		_, err := Fetch(t.Context(), Env{ConfigServerURL: a.URL, Profile: "dev", ConfigServerPassword: "pw"})
		return err
	}
	for to, want := range map[string][]string{
		"/end":          {"a" + first + " true", "a/end true"},
		b.URL + "/end":  {"a" + first + " true", "b/end false"}, // 호스트가 같고 포트만 달라도 다른 origin 이다
		b.URL + "/back": {"a" + first + " true", "b/back false", "a/end false"},
	} {
		if err := fetch(to, 0); err != nil || !slices.Equal(seen, want) {
			t.Errorf("%s: %v, %v, want %v", to, seen, err, want)
		}
	}
	if err := fetch("/again", 20); err != nil || len(seen) != 21 {
		t.Errorf("20번: %v, 요청 %d건", err, len(seen))
	}
	if err := fetch("/again", 21); err == nil || len(seen) != 21 {
		t.Errorf("21번: %v, 요청 %d건", err, len(seen))
	}
}

func TestReadInstanceEnv(t *testing.T) {
	env := map[string]string{"INSTANCE_HOSTNAME": "gw-1", "INSTANCE_IP_ADDR": "10.0.0.9"}
	lookup := func(name string) (string, bool) { value, ok := env[name]; return value, ok }
	if host, ip, err := ReadInstanceEnv(lookup); host != "gw-1" || ip != "10.0.0.9" || err != nil {
		t.Errorf("%q %q %v", host, ip, err)
	}
	for _, name := range []string{"INSTANCE_IP_ADDR", "INSTANCE_HOSTNAME"} {
		env[name] = ""
		if _, _, err := ReadInstanceEnv(lookup); err == nil || err.Error() != "Missing required env var: "+name {
			t.Errorf("%s 가 비어 있으면 시작하지 않는다: %v", name, err)
		}
	}
}
