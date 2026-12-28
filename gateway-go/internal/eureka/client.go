// Package eureka 는 Eureka REST API 를 부른다. 지금은 조회만 한다. 등록, 갱신, 해제는 #137 에서 Client 에 더한다.
package eureka

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"gateway-go/internal/js"
)

// InvalidPort 는 켜져 있지만 정수가 아닌 포트다. 업스트림 정책이 걸러 낸다.
const InvalidPort = -1

// Instance 는 Eureka 가 알려 준 인스턴스 하나다. 주소와 포트는 아직 믿을 수 없는 값이다(upstream.Policy 참고).
type Instance struct {
	IPAddr string
	// Port 는 HTTP 포트다. 꺼져 있거나 없으면 0 이다.
	Port   int
	Status string
}

type server struct {
	base               string
	username, password string
	hasAuth            bool
}

// Client 는 여러 고루틴에서 함께 쓸 수 있다.
type Client struct {
	servers []server
	http    *http.Client
	// preferred 는 마지막으로 답한 서버의 순번이다. 다음 조회를 여기서 시작한다. 힌트일 뿐이라 경합해도 괜찮다.
	preferred atomic.Int32
}

var joinedURLs = regexp.MustCompile(`(?i)[,;\s]\s*https?://`)

// New 는 서버 주소를 검사한다. 주소에 비밀번호가 있을 수 있으므로 오류에 원문을 싣지 않는다.
func New(serviceURLs []string, requestTimeout time.Duration) (*Client, error) {
	c := &Client{http: &http.Client{
		Timeout:   requestTimeout,
		Transport: &http.Transport{MaxIdleConnsPerHost: 16, IdleConnTimeout: 4 * time.Second},
		// 리다이렉트를 따라가지 않는다. 3xx 도 확정된 실패로 본다.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	for _, raw := range serviceURLs {
		raw = strings.TrimFunc(raw, func(r rune) bool { return r <= ' ' })
		u, err := url.Parse(raw)
		if err != nil {
			return nil, errors.New("Invalid Eureka service URL: could not be parsed " +
				"(special characters in the user name or password must be percent-encoded)")
		}
		_, portErr := strconv.ParseUint(cmp.Or(u.Port(), "0"), 10, 16)
		if portErr != nil || (u.Scheme != "http" && u.Scheme != "https") || !js.ValidURLHost(u.Hostname()) || u.RawQuery != "" || u.Fragment != "" ||
			strings.Contains(u.Path, "@") || joinedURLs.MatchString(raw) {
			return nil, errors.New("Invalid Eureka service URL: must be one http(s) URL per entry with a valid host and port, without query or fragment")
		}
		s := server{hasAuth: u.User != nil, username: u.User.Username()}
		s.password, _ = u.User.Password()
		u.User = nil
		s.base = strings.TrimRight(u.String(), "/")
		c.servers = append(c.servers, s)
	}
	return c, nil
}

// definitiveError 는 서버가 확정해서 답한 실패다. 다른 서버로 넘어가지 않는다.
type definitiveError struct{ error }

// Instances 는 GET /apps/{APP} 을 부른다. 404 는 빈 목록이다. 무응답과 5xx 면 다음 서버를 시도한다.
func (c *Client) Instances(ctx context.Context, app string) ([]Instance, error) {
	start := int(c.preferred.Load())
	var err error
	for i := range c.servers {
		index := (start + i) % len(c.servers)
		var instances []Instance
		if instances, err = c.lookup(ctx, c.servers[index], app); err == nil {
			c.preferred.Store(int32(index))
			return instances, nil
		}
		if errors.As(err, &definitiveError{}) {
			break
		}
	}
	return nil, err
}

func (c *Client) lookup(ctx context.Context, s server, app string) ([]Instance, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+"/apps/"+url.PathEscape(strings.ToUpper(app)), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if s.hasAuth {
		req.SetBasicAuth(s.username, s.password)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound:
		return nil, nil
	case res.StatusCode >= 500:
		return nil, fmt.Errorf("Eureka discovery request failed with status %d", res.StatusCode)
	case res.StatusCode/100 != 2:
		return nil, definitiveError{fmt.Errorf("Eureka discovery request failed with status %d", res.StatusCode)}
	}
	var body any
	raw, err := io.ReadAll(res.Body)
	if err == nil {
		err = json.Unmarshal(raw, &body)
	}
	if err != nil {
		return nil, definitiveError{fmt.Errorf("Eureka discovery response was not readable JSON: %w", err)}
	}
	instances, err := parseApplication(body)
	if err != nil {
		return nil, definitiveError{fmt.Errorf("Malformed Eureka discovery response: %w", err)}
	}
	return instances, nil
}

// parseApplication 은 하나라도 형식이 틀리면 전체를 거부한다. NestJS 가 쓰는 Eureka 클라이언트와 같은 규칙이다.
func parseApplication(body any) ([]Instance, error) {
	root, _ := body.(map[string]any)
	application, ok := root["application"].(map[string]any)
	if !ok {
		return nil, errors.New(`"application" is missing`)
	}
	raw, present := application["instance"]
	if !present {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		list = []any{raw} // 인스턴스가 하나면 배열이 아니라 객체로 온다
	}
	instances := make([]Instance, 0, len(list))
	for _, item := range list {
		instance, err := parseInstance(item)
		if err != nil {
			return nil, err
		}
		instances = append(instances, instance)
	}
	return instances, nil
}

func parseInstance(raw any) (Instance, error) {
	fields, ok := raw.(map[string]any)
	if !ok {
		return Instance{}, errors.New(`an "instance" entry is not an object`)
	}
	for _, name := range []string{"instanceId", "app"} {
		if text, _ := fields[name].(string); text == "" {
			return Instance{}, fmt.Errorf("%q is missing", name)
		}
	}
	if _, ok := fields["hostName"].(string); !ok {
		return Instance{}, errors.New(`"hostName" is missing`)
	}
	var instance Instance
	if instance.IPAddr, ok = fields["ipAddr"].(string); !ok {
		return Instance{}, errors.New(`"ipAddr" is missing`)
	}
	instance.Status, _ = fields["status"].(string)
	if !slices.Contains([]string{"UP", "DOWN", "STARTING", "OUT_OF_SERVICE", "UNKNOWN"}, instance.Status) {
		return Instance{}, errors.New(`"status" is not a recognized value`)
	}
	var err error
	if instance.Port, err = parsePort(fields, "port"); err != nil {
		return Instance{}, err
	}
	if _, err = parsePort(fields, "securePort"); err != nil {
		return Instance{}, err
	}
	if raw, present := fields["metadata"]; present {
		metadata, ok := raw.(map[string]any)
		for key, value := range metadata {
			_, isString := value.(string)
			ok = ok && (isString || key == "@class")
		}
		if !ok {
			return Instance{}, errors.New(`"metadata" is not a map of strings`)
		}
	}
	return instance, nil
}

func parsePort(fields map[string]any, name string) (int, error) {
	raw, present := fields[name]
	if !present {
		return 0, nil
	}
	port, ok := raw.(map[string]any)
	if !ok {
		return 0, fmt.Errorf("%q is not an object", name)
	}
	if enabled := port["@enabled"]; enabled != true && enabled != "true" {
		return 0, nil
	}
	value, ok := port["$"].(float64)
	if !ok {
		return 0, fmt.Errorf(`"%s.$" is not a number`, name)
	}
	if value != math.Trunc(value) || value < 1 || value > math.MaxUint16 {
		return InvalidPort, nil
	}
	return int(value), nil
}
