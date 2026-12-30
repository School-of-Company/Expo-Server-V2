package config

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"gateway-go/internal/redact"
)

// Env 는 Config 서버를 부르는 데 필요한 환경 변수다.
type Env struct{ ConfigServerURL, Profile, ConfigServerPassword string }

// ReadEnv 는 lookup(보통 os.LookupEnv)으로 필수 값을 읽는다. 없으면 시작하지 않도록 오류를 돌려준다.
func ReadEnv(lookup func(string) (string, bool)) (Env, error) {
	configServerURL, _ := lookup("CONFIG_SERVER_URL")
	if configServerURL == "" {
		return Env{}, errors.New("Missing required env var: CONFIG_SERVER_URL")
	}
	profile, ok := lookup("PROFILE")
	if !ok {
		profile, _ = lookup("NODE_ENV")
	}
	if profile == "" {
		return Env{}, errors.New("Missing required env var: PROFILE (or NODE_ENV)")
	}
	password, _ := lookup("CONFIG_SERVER_PASSWORD")
	return Env{configServerURL, profile, password}, nil
}

// ReadInstanceEnv 는 Eureka 에 알릴 이 게이트웨이의 호스트 이름과 IP 를 읽는다. 둘 다 필수다.
func ReadInstanceEnv(lookup func(string) (string, bool)) (hostName, ipAddr string, err error) {
	hostName, _ = lookup("INSTANCE_HOSTNAME")
	if hostName == "" {
		return "", "", errors.New("Missing required env var: INSTANCE_HOSTNAME")
	}
	ipAddr, _ = lookup("INSTANCE_IP_ADDR")
	if ipAddr == "" {
		return "", "", errors.New("Missing required env var: INSTANCE_IP_ADDR")
	}
	return hostName, ipAddr, nil
}

// ListenPort 는 PORT 환경 변수, 설정의 port, 3000 순서로 고른다. 범위를 벗어난 값은 net.Listen 이 거부한다.
func ListenPort(env string, configured float64) string {
	port, err := strconv.ParseFloat(strings.TrimSpace(env), 64)
	if port != 0 && !math.IsNaN(port) && (err == nil || errors.Is(err, strconv.ErrRange)) {
		configured = port // 숫자지만 포트가 아닌 값도 그대로 넘긴다. 조용히 다른 포트로 시작하지 않는다.
	}
	if configured != 0 {
		return strconv.FormatFloat(configured, 'f', -1, 64)
	}
	return "3000"
}

// Fetch 는 GET /configs/gateway/:profile 을 한 번 부른다. 재시도하지 않으며, 제한 시간은 ctx 로 정한다.
// 응답 본문에는 공개키와 비밀이 있으므로 어떤 오류에도 싣지 않는다.
func Fetch(ctx context.Context, env Env) (*Config, error) {
	base, err := url.Parse(env.ConfigServerURL)
	// URL 에 적힌 비밀번호는 오류와 로그로 샌다. Node 의 fetch 처럼 거부한다.
	// "user:pw@host" 는 scheme 이 "user" 인 URL 로 읽혀 User 가 비므로 scheme 과 host 도 확인한다.
	if err != nil || base.User != nil || base.Host == "" || (base.Scheme != "http" && base.Scheme != "https") {
		return nil, errors.New("CONFIG_SERVER_URL must be an http(s) URL without credentials")
	}
	target := strings.TrimRight(env.ConfigServerURL, "/") + "/configs/gateway/" + url.PathEscape(env.Profile)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, errors.New("CONFIG_SERVER_URL is not a valid URL")
	}
	if env.ConfigServerPassword != "" {
		req.SetBasicAuth("gateway", env.ConfigServerPassword)
	}
	// 기본 Transport 는 HTTP_PROXY 를 따른다. 내부 서버를 부르므로 쓰지 않는다.
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: checkRedirect}
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Could not reach Config Server: %w", redact.Error(err))
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return nil, fmt.Errorf("Config Server responded %d for %s", res.StatusCode, target)
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, fmt.Errorf("Could not read Config Server response: %w", redact.Error(err))
	}
	return Parse(body)
}

// checkRedirect 는 Node 의 fetch 와 같다. 20번까지 따라가고, 한 번이라도 다른 origin 을 거치면 비밀번호를 뺀다.
// net/http 의 기본 규칙은 포트와 scheme 을 보지 않고 하위 도메인에도 비밀번호를 보낸다.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > 20 {
		return errors.New("stopped after 20 redirects")
	}
	for _, previous := range via {
		if previous.URL.Scheme != req.URL.Scheme || previous.URL.Host != req.URL.Host {
			req.Header.Del("Authorization")
		}
	}
	return nil
}
