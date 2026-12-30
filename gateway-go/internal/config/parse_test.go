package config

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const base = `"jwt":{"publicKey":"pem"},"eureka":{"serviceUrl":"http://eureka:8761/eureka"},"routing":{"prefixes":{"/forms":"expo-form-server"}}`

func with(extra string) string { return "{" + base + "," + extra + "}" }

// gateway/src/bootstrap/gateway-config.validate.ts 와 받아들이고 거부하는 값이 같아야 한다.
func TestParseAcceptsAndRejects(t *testing.T) {
	services := func(n int) string {
		return `[` + strings.TrimSuffix(strings.Repeat(`{"name":"a","url":"/a"},`, n), ",") + `]`
	}
	docs := func(extra string) string {
		return with(`"docs":{"enabled":true,"services":[{"name":"참여","url":"/attendance/v3/api-docs"}]` + extra + `}`)
	}
	for body, want := range map[string]bool{
		"{" + base + "}": true, "null": false, `"nope"`: false, "[]": false, "{}": false,
		`{"jwt":{},"eureka":{"serviceUrl":"u"},"routing":{"prefixes":{"/a":"b"}}}`:                      false,
		`{"jwt":{"publicKey":""},"eureka":{"serviceUrl":"u"},"routing":{"prefixes":{"/a":"b"}}}`:        false,
		`{"JWT":{"publicKey":"k"},"eureka":{"serviceUrl":"u"},"routing":{"prefixes":{"/a":"b"}}}`:       false,
		`{"jwt":{"publicKey":"k"},"eureka":{},"routing":{"prefixes":{"/a":"b"}}}`:                       false,
		`{"jwt":{"publicKey":"k"},"eureka":{"serviceUrl":[]},"routing":{"prefixes":{"/a":"b"}}}`:        false,
		`{"jwt":{"publicKey":"k"},"eureka":{"serviceUrl":["a",""]},"routing":{"prefixes":{"/a":"b"}}}`:  false,
		`{"jwt":{"publicKey":"k"},"eureka":{"serviceUrl":["a","b"]},"routing":{"prefixes":{"/a":"b"}}}`: true,
		`{"jwt":{"publicKey":"k"},"eureka":{"serviceUrl":"u"}}`:                                         false,
		`{"jwt":{"publicKey":"k"},"eureka":{"serviceUrl":"u"},"routing":{"prefixes":{}}}`:               false,
		`{"jwt":{"publicKey":"k"},"eureka":{"serviceUrl":"u"},"routing":{"prefixes":{"a":1}}}`:          false,
		`{"jwt":{"publicKey":"k"},"eureka":{"serviceUrl":"u"},"routing":{"prefixes":["a"]}}`:            false,

		// 모르는 키는 값과 관계없이 받아들인다.
		with(`"future":{"x":[1e999,null]}`): true,

		with(`"port":3000`): true, with(`"port":"3000"`): false, with(`"port":null`): false,

		with(`"rateLimit":{"ttlSeconds":60,"limit":100}`):                                                  true,
		with(`"rateLimit":{"ttlSeconds":60.0,"limit":1e2}`):                                                true,
		with(`"rateLimit":{"ttlSeconds":9007199254740991,"limit":1}`):                                      true,
		with(`"rateLimit":{"ttlSeconds":9007199254740992,"limit":1}`):                                      false,
		with(`"rateLimit":{"ttlSeconds":1e999,"limit":1}`):                                                 false,
		with(`"rateLimit":{"ttlSeconds":"sixty","limit":100}`):                                             false,
		with(`"rateLimit":{"ttlSeconds":0,"limit":100}`):                                                   false,
		with(`"rateLimit":{"ttlSeconds":60,"limit":1.5}`):                                                  false,
		with(`"rateLimit":{"ttlSeconds":60}`):                                                              false,
		with(`"rateLimit":null`):                                                                           false,
		with(`"rateLimit":{"ttlSeconds":60,"limit":1,"other":null}`):                                       true,
		with(`"rateLimit":{"ttlSeconds":60,"limit":1,"sms":null}`):                                         false,
		with(`"rateLimit":{"ttlSeconds":60,"limit":1,"sms":{}}`):                                           false,
		with(`"rateLimit":{"ttlSeconds":60,"limit":1,"survey":"10"}`):                                      false,
		with(`"rateLimit":{"ttlSeconds":60,"limit":1,"participantAuthCode":{"ttlSeconds":600,"limit":0}}`): false,
		with(`"rateLimit":{"ttlSeconds":60,"limit":1,"signin":{"ttlSeconds":-1,"limit":1}}`):               false,
		with(`"rateLimit":{"ttlSeconds":60,"limit":1,"signin":{"ttlSeconds":600,"limit":10}}`):             true,

		with(`"publicPaths":[]`): true, with(`"publicPaths":["/health","POST /auth"]`): true,
		with(`"publicPaths":"/auth"`): false, with(`"publicPaths":null`): false, with(`"publicPaths":[1]`): false,
		with(`"publicPaths":[""]`): false, with(`"publicPaths":["post /auth"]`): false,

		with(`"cors":{"allowedOrigins":["https://expo.example.com","http://localhost:3000"]}`): true,
		with(`"cors":null`): false, with(`"cors":{}`): false, with(`"cors":{"allowedOrigins":[]}`): false,
		with(`"cors":{"allowedOrigins":["*"]}`): false, with(`"cors":{"allowedOrigins":["https://a.b",1]}`): false,

		with(`"trustedProxies":[]`): true, with(`"trustedProxies":["198.51.100.7","2001:db8::/64"]`): true,
		with(`"trustedProxies":"198.51.100.7"`): false, with(`"trustedProxies":["0.0.0.0/0"]`): false,

		with(`"upstream":{}`): true,
		with(`"upstream":{"allowedCidrs":["10.0.0.0/8","2001:db8::/32"],"allowedPorts":{"min":8000,"max":8999}}`): true,
		with(`"upstream":[]`): false, with(`"upstream":null`): false,
		with(`"upstream":{"allowedCidrs":[]}`): false, with(`"upstream":{"allowedCidrs":null}`): false,
		with(`"upstream":{"allowedCidrs":["10.0.0.0/33"]}`): false, with(`"upstream":{"allowedCidrs":"ten"}`): false,
		with(`"upstream":{"allowedPorts":null}`): false, with(`"upstream":{"allowedPorts":{"min":9000,"max":8000}}`): false,
		with(`"upstream":{"allowedPorts":{"min":0,"max":80}}`): false, with(`"upstream":{"allowedPorts":{"min":1,"max":70000}}`): false,
		with(`"upstream":{"allowedPorts":{"min":"1","max":80}}`): false, with(`"upstream":{"allowedPorts":{"min":1.5,"max":80}}`): false,

		with(`"bff":{}`): true, with(`"bff":{"token":"` + strings.Repeat("a", 32) + `"}`): true, with(`"bff":{"token":"` + strings.Repeat("a", 256) + `"}`): true,
		with(`"bff":"x"`): false, with(`"bff":null`): false, with(`"bff":[]`): false, with(`"bff":{"token":123}`): false, with(`"bff":{"token":null}`): false,
		with(`"bff":{"token":"` + strings.Repeat("a", 31) + `"}`): false, with(`"bff":{"token":"` + strings.Repeat("a", 257) + `"}`): false,
		with(`"bff":{"token":"` + strings.Repeat("a", 32) + ` b"}`): false, with(`"bff":{"token":"` + strings.Repeat("a", 32) + `한"}`): false,

		with(`"docs":{"enabled":false,"services":1,"requireAuth":true}`): true,
		with(`"docs":"on"`): false, with(`"docs":[]`): false, with(`"docs":null`): false, with(`"docs":{}`): false, with(`"docs":{"enabled":"true"}`): false,
		with(`"docs":{"enabled":true}`): false, with(`"docs":{"enabled":true,"services":[]}`): false, with(`"docs":{"enabled":true,"services":{"name":"a","url":"/a"}}`): false,
		with(`"docs":{"enabled":true,"services":` + services(30) + `}`): true, with(`"docs":{"enabled":true,"services":` + services(31) + `}`): false,
		with(`"docs":{"enabled":true,"services":[null]}`): false, with(`"docs":{"enabled":true,"services":[{"name":"","url":"/a"}]}`): false,
		with(`"docs":{"enabled":true,"services":[{"name":"a"}]}`): false, with(`"docs":{"enabled":true,"services":[{"name":"a","url":"a/b"}]}`): false,
		with(`"docs":{"enabled":true,"services":[{"name":"a","url":"https://evil.example/x"}]}`): false, with(`"docs":{"enabled":true,"services":[{"name":"a","url":"/a//b"}]}`): false,
		with(`"docs":{"enabled":true,"services":[{"name":"a","url":"/\\evil"}]}`): false, with(`"docs":{"enabled":true,"services":[{"name":"a","url":"/a\u00a0b"}]}`): false,
		with(`"docs":{"enabled":true,"services":[{"name":"a","url":"/a\u0000b"}]}`): false,
		docs(``): true, docs(`,"title":""`): false, docs(`,"title":null`): false,
		docs(`,"title":"` + strings.Repeat("가", 100) + `"`): true, docs(`,"title":"` + strings.Repeat("가", 101) + `"`): false,
		docs(`,"title":"` + strings.Repeat("😀", 50) + `"`): true, docs(`,"title":"` + strings.Repeat("😀", 51) + `"`): false,
		docs(`,"tryItOut":"no"`): false, docs(`,"requireAuth":"yes"`): false, docs(`,"requireAuth":true`): false, docs(`,"requireAuth":false`): true,
		docs(`,"requireAuth":true,"tryItOut":false,"basicAuth":{"username":"docs-reader","password":"correct-horse-battery"}`): true,
		docs(`,"basicAuth":null`): false, docs(`,"basicAuth":"a:b"`): false, docs(`,"basicAuth":{"username":"","password":"correct-horse-battery"}`): false,
		docs(`,"basicAuth":{"username":"a:b","password":"correct-horse-battery"}`): false, docs(`,"basicAuth":{"username":"a","password":"short"}`): false,
		docs(`,"basicAuth":{"username":"a"}`): false, docs(`,"basicAuth":{"username":"a","password":"` + strings.Repeat("p", 129) + `"}`): false,
	} {
		if _, err := Parse([]byte(body)); (err == nil) != want {
			t.Errorf("Parse(%s) err = %v, want ok=%v", body, err, want)
		}
	}
}

func TestParseValues(t *testing.T) {
	cfg, err := Parse([]byte(with(`"port":3100,"publicPaths":[],
		"rateLimit":{"ttlSeconds":60,"limit":100,"signin":{"ttlSeconds":600,"limit":10}},
		"cors":{"allowedOrigins":["https://a.b"]},"trustedProxies":["198.51.100.7"],
		"bff":{"token":"0123456789012345678901234567890123"},
		"upstream":{"allowedCidrs":["10.0.0.0/8"],"allowedPorts":{"min":8000,"max":8999}},
		"docs":{"enabled":true,"title":"T","services":[{"name":"n","url":"/u"}],"tryItOut":false,"basicAuth":{"username":"reader","password":"correct-horse-battery"}}`)))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 3100 || cfg.JWTPublicKey != "pem" || cfg.Eureka.ServiceURLs[0] != "http://eureka:8761/eureka" || cfg.Prefixes["/forms"] != "expo-form-server" {
		t.Errorf("필수 값: %+v", cfg)
	}
	if cfg.RateLimit.Default != (Limit{60, 100}) || *cfg.RateLimit.Signin != (Limit{600, 10}) || cfg.RateLimit.SMS != nil {
		t.Errorf("rateLimit: %+v", cfg.RateLimit)
	}
	if cfg.PublicPaths.Match("GET", "/health") {
		t.Error("빈 publicPaths 에 기본값을 넣으면 안 된다")
	}
	if cfg.AllowedOrigins[0] != "https://a.b" || len(cfg.TrustedProxies) != 1 || len(cfg.BFFToken) != 34 {
		t.Errorf("cors, trustedProxies, bff: %+v", cfg)
	}
	if cfg.Upstream.AllowedPorts != (PortRange{8000, 8999}) || len(cfg.Upstream.AllowedCIDRs) != 1 {
		t.Errorf("upstream: %+v", cfg.Upstream)
	}
	if d := cfg.Docs; d == nil || d.Title != "T" || d.Services[0] != (DocsService{"n", "/u"}) || d.TryItOut || d.BasicAuth.Username != "reader" {
		t.Errorf("docs: %+v", d)
	}
}

func TestParseDefaults(t *testing.T) {
	cfg, err := Parse([]byte("{" + base + "}"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RateLimit.Default != (Limit{60, 100}) || cfg.Docs != nil || cfg.AllowedOrigins != nil || cfg.BFFToken != "" ||
		cfg.Upstream.AllowedCIDRs != nil || cfg.Upstream.AllowedPorts != (PortRange{1, 65535}) || cfg.Eureka.RequestTimeout.Seconds() != 5 {
		t.Errorf("기본값: %+v", cfg)
	}
	for _, r := range [][2]string{{"GET", "/health"}, {"POST", "/auth"}, {"POST", "/auth/signin"}, {"PATCH", "/auth"}} {
		if !cfg.PublicPaths.Match(r[0], r[1]) {
			t.Errorf("기본 공개 경로가 아니다: %v", r)
		}
	}
	if cfg.PublicPaths.Match("DELETE", "/auth") {
		t.Error("DELETE /auth 는 공개가 아니다")
	}
	if cfg, err := Parse([]byte(with(`"docs":{"enabled":false,"services":[{"name":"n","url":"/u"}]}`))); err != nil || cfg.Docs != nil {
		t.Errorf("꺼진 docs 는 nil 이어야 한다: %+v, %v", cfg, err)
	}
	if cfg, err := Parse([]byte(with(`"docs":{"enabled":true,"services":[{"name":"n","url":"/u"}]}`))); err != nil || !cfg.Docs.TryItOut {
		t.Errorf("tryItOut 기본값은 true 다: %v", err)
	}
}

func TestParseEurekaTimeout(t *testing.T) {
	parse := func(v string) (*Config, error) {
		return Parse([]byte(strings.Replace("{"+base+"}", `"serviceUrl"`, `"requestTimeoutMs":`+v+`,"serviceUrl"`, 1)))
	}
	if cfg, err := parse("1500"); err != nil || cfg.Eureka.RequestTimeout.Milliseconds() != 1500 {
		t.Errorf("requestTimeoutMs: %+v, %v", cfg, err)
	}
	if cfg, err := parse("null"); err != nil || cfg.Eureka.RequestTimeout.Milliseconds() != 5000 {
		t.Errorf("null 은 기본값이다: %+v, %v", cfg, err)
	}
	for _, bad := range []string{"0", "-1", "1.5", `"5000"`, "2147483648", "9300000000000"} {
		if _, err := parse(bad); err == nil {
			t.Errorf("requestTimeoutMs %s 는 거부해야 한다", bad)
		}
	}
}

func TestParseErrorsHideSecrets(t *testing.T) {
	for _, body := range []string{
		with(`"bff":{"token":"leaked-secret with space 000000000000"}`),
		with(`"docs":{"enabled":true,"services":[{"name":"a","url":"/a"}],"basicAuth":{"username":"a:b","password":"leaked-secret-1"}}`),
		with(`"docs":{"enabled":true,"services":[{"name":"a","url":"/a"}],"basicAuth":{"username":"a","password":"leaked-secret` + strings.Repeat("p", 129) + `"}}`),
		`{"jwt":{"publicKey":"leaked-secret"} oops`,
	} {
		if !json.Valid([]byte(body)) && !strings.HasSuffix(body, "oops") {
			t.Fatalf("테스트 입력이 JSON 이 아니다: %s", body)
		}
		if _, err := Parse([]byte(body)); err == nil || strings.Contains(err.Error(), "leaked") {
			t.Errorf("err = %v", err)
		}
	}
}

// 기댓값은 gateway/src 의 isTrustedProxyEntry 와 isExactOrigin 을 Node 26 에서 실행해 얻었다.
func TestTrustedProxyEntry(t *testing.T) {
	for entry, want := range map[string]bool{
		"198.51.100.7": true, "198.51.100.0/24": true, "198.51.100.0/024": true, "2001:db8::/64": true, "2001:db8::1": true,
		"0:0:ffff::1": true, "0:ffff:1:2:3:4:5:6": true, "1:0:0:2::1/64": true,
		"198.51.100.0/23": false, "0.0.0.0/0": false, "2001:db8::/63": false, "::ffff:198.51.100.7": false, "::ffff:c633:6407": false,
		"::ffff:1": false, "::ffff:1:2:3": false, "0:0:ffff:1:2:3:4:5": false, "0:0:0:0:ffff:0:0:1": false, "::198.51.100.7": false,
		"fe80::1%1": false, "host": false, "loopback": false, "": false,
	} {
		if _, ok := parseTrustedProxy(entry); ok != want {
			t.Errorf("parseTrustedProxy(%q) = %v, want %v", entry, ok, want)
		}
	}
}

func TestExactOrigin(t *testing.T) {
	for origin, want := range map[string]bool{
		"https://expo.example.com": true, "http://localhost:3000": true, "https://a.b:80": true, "https://a.b:65535": true, "https://a.b:0": true,
		"https://a.b.": true, "https://a..b": true, "http://127.0.0.1:3000": true, "http://a.0xg": true, "http://1.2.3.4x": true,
		"http://[::1]:3000": true, "http://[::ffff:102:304]": true, "http://[1::2:0:0:3]": true, "https://xn--bj0bj06e.com": true,
		"https://a_b.c": true, "https://-a.b": true, "https://*.a.com": true,
		"https://a.b:443": false, "http://a.b:80": false, "https://a.b:0443": false, "https://a.b:": false, "https://a.b:65536": false,
		"http://127.1": false, "http://1.2.3": false, "http://a.1": false, "http://0x7f.0.0.1": false, "http://a.0x1": false, "http://1.2.3.4.": false,
		"http://256.1.1.1": false, "https://a.09": false, "http://1": false,
		"http://[0:0::1]": false, "http://[::FFFF:1.2.3.4]": false, "http://[::1%1]": false, "http://[::1": false, "http://[2001:db8::0:1]": false,
		"https://한글.com": false, "https://a b.c": false, "https://a%41.c": false, "https://u@a.b": false, "https://u:p@a.b": false,
		"https://a.b?x": false, "https://a.b#x": false, "https://a.b/": false, `https://a.b\`: false, "https://a^b.c": false, "https://a|b.c": false, "https://a<b": false,
		"HTTPS://a.b": false, "https://a.B": false, "https:/a.b": false, "https:a.b": false, "https://": false, "null": false, "*": false, "ftp://a.b": false,
		" https://a.b": false, "https://a.b\n": false, "https://a\x7fb.c": false,
	} {
		if got := isExactOrigin(origin); got != want {
			t.Errorf("isExactOrigin(%q) = %v, want %v", origin, got, want)
		}
	}
}

func TestParseEurekaLease(t *testing.T) {
	for fields, want := range map[string]bool{
		``: true, `,"heartbeatIntervalSeconds":10,"leaseDurationSeconds":20`: true, `,"heartbeatIntervalSeconds":null`: true,
		`,"heartbeatIntervalSeconds":90`: false, `,"leaseDurationSeconds":30`: false, `,"heartbeatIntervalSeconds":0`: false, `,"leaseDurationSeconds":90.5`: false,
		`,"heartbeatIntervalSeconds":"30"`: false, `,"heartbeatIntervalSeconds":3000000,"leaseDurationSeconds":3000001`: false,
	} {
		cfg, err := Parse([]byte(strings.Replace("{"+base+"}", `/eureka"`, `/eureka"`+fields, 1)))
		if (err == nil) != want {
			t.Errorf("%s: err = %v, want ok=%v", fields, err, want)
		}
		if fields == "" && (cfg.Eureka.Heartbeat != 30*time.Second || cfg.Eureka.Lease != 90*time.Second) {
			t.Errorf("기본값 %v, %v", cfg.Eureka.Heartbeat, cfg.Eureka.Lease)
		}
	}
}
