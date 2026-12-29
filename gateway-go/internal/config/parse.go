package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"gateway-go/internal/auth"
	"gateway-go/internal/js"
	"gateway-go/internal/netrange"
)

const (
	maxSafeInteger = 1<<53 - 1
	// maxTimeoutMs 는 Node 타이머의 상한이다. 훨씬 큰 값은 time.Duration 이 넘쳐 제한 시간이 사라진다.
	maxTimeoutMs = math.MaxInt32

	docsMaxServices       = 30
	docsMaxText           = 100
	docsMinPasswordLength = 12
	docsMaxAuthLength     = 128
)

// object 는 JSON 객체다. 구조체로 바로 읽지 않는 이유는 세 가지다. encoding/json 은 키의 대소문자를 구별하지 않고,
// 없는 키와 null 을 구별하지 못하고, 범위를 넘는 숫자 하나 때문에 전체를 거부한다. 셋 다 NestJS 와 다르다.
type object = map[string]any

func invalid(reason string) error { return errors.New("Invalid gateway config: " + reason) }

// Parse 는 Config 서버 응답을 검증한다. 규칙은 gateway/src/bootstrap/gateway-config.validate.ts 와 같다.
// 모르는 키는 무시한다. 오류에는 어느 항목이 틀렸는지만 적고 비밀 값은 싣지 않는다.
func Parse(body []byte) (*Config, error) {
	if !json.Valid(body) {
		return nil, errors.New("Config Server response was not valid JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var raw any
	if err := decoder.Decode(&raw); err != nil {
		return nil, errors.New("Config Server response was not valid JSON")
	}
	root, ok := raw.(object)
	if !ok {
		return nil, invalid("response body is not an object")
	}

	cfg := &Config{}
	// 앞의 세 항목은 안전한 기본값이 없어 반드시 있어야 한다.
	for _, parse := range []func(object, *Config) error{
		parseJWT, parseEureka, parseRouting,
		parseRateLimit, parsePublicPaths, parseDocs, parseCORS, parseTrustedProxies, parseUpstream, parseBFF, parsePort,
	} {
		if err := parse(root, cfg); err != nil {
			return nil, err
		}
	}
	return cfg, nil
}

func parseJWT(root object, cfg *Config) error {
	jwt, _ := root["jwt"].(object)
	if cfg.JWTPublicKey, _ = jwt["publicKey"].(string); cfg.JWTPublicKey == "" {
		return invalid("jwt.publicKey is required and must be a non-empty string")
	}
	return nil
}

func parseEureka(root object, cfg *Config) error {
	eureka, _ := root["eureka"].(object)
	if one, ok := eureka["serviceUrl"].(string); ok {
		cfg.Eureka.ServiceURLs = []string{one}
	} else {
		cfg.Eureka.ServiceURLs, _ = stringList(eureka["serviceUrl"])
	}
	if len(cfg.Eureka.ServiceURLs) == 0 || slices.Contains(cfg.Eureka.ServiceURLs, "") {
		return invalid("eureka.serviceUrl is required and must be a non-empty string or array of strings")
	}
	cfg.Eureka.RequestTimeout = 5 * time.Second
	if timeout := eureka["requestTimeoutMs"]; timeout != nil {
		ms, ok := integer(timeout)
		if !ok || ms <= 0 || ms > maxTimeoutMs {
			return invalid(fmt.Sprintf("eureka.requestTimeoutMs must be a positive integer of at most %d", maxTimeoutMs))
		}
		cfg.Eureka.RequestTimeout = time.Duration(ms) * time.Millisecond
	}
	cfg.Eureka.Heartbeat, cfg.Eureka.Lease = 30*time.Second, 90*time.Second
	for name, into := range map[string]*time.Duration{"heartbeatIntervalSeconds": &cfg.Eureka.Heartbeat, "leaseDurationSeconds": &cfg.Eureka.Lease} {
		if raw := eureka[name]; raw != nil {
			seconds, ok := integer(raw)
			if !ok || seconds <= 0 || seconds > maxTimeoutMs/1000 {
				return invalid(fmt.Sprintf("eureka.%s must be a positive integer of at most %d", name, maxTimeoutMs/1000))
			}
			*into = time.Duration(seconds) * time.Second
		}
	}
	if cfg.Eureka.Heartbeat >= cfg.Eureka.Lease {
		return invalid("eureka.heartbeatIntervalSeconds must be smaller than eureka.leaseDurationSeconds")
	}
	return nil
}

func parseRouting(root object, cfg *Config) error {
	routing, _ := root["routing"].(object)
	prefixes, _ := routing["prefixes"].(object)
	cfg.Prefixes = make(map[string]string, len(prefixes))
	valid := len(prefixes) > 0
	for prefix, app := range prefixes {
		name, ok := app.(string)
		valid = valid && ok
		cfg.Prefixes[prefix] = name
	}
	if !valid {
		return invalid("routing.prefixes is required and must be a non-empty map of path prefix to Eureka app name")
	}
	return nil
}

func parseRateLimit(root object, cfg *Config) error {
	cfg.RateLimit.Default = Limit{TTLSeconds: 60, Limit: 100}
	raw, present := root["rateLimit"]
	if !present {
		return nil
	}
	policy, ok := limit(raw)
	if !ok {
		return invalid("rateLimit.ttlSeconds and rateLimit.limit must be positive safe integers when rateLimit is present")
	}
	cfg.RateLimit.Default = policy
	for name, into := range map[string]**Limit{
		"sms": &cfg.RateLimit.SMS, "survey": &cfg.RateLimit.Survey,
		"participantAuthCode": &cfg.RateLimit.ParticipantAuthCode, "signin": &cfg.RateLimit.Signin,
	} {
		named, present := raw.(object)[name]
		if !present {
			continue
		}
		policy, ok := limit(named)
		if !ok {
			return invalid(fmt.Sprintf("rateLimit.%[1]s.ttlSeconds and rateLimit.%[1]s.limit must be positive safe integers", name))
		}
		*into = &policy
	}
	return nil
}

func parsePublicPaths(root object, cfg *Config) error {
	entries := []string{"/health", "POST /auth", "POST /auth/signin", "PATCH /auth"}
	if raw, present := root["publicPaths"]; present {
		var ok bool
		if entries, ok = stringList(raw); !ok {
			return invalid(`publicPaths must be an array of "/prefix" or "METHOD /path" strings`)
		}
	}
	var err error
	if cfg.PublicPaths, err = auth.CompilePublicPaths(entries); err != nil {
		return invalid("publicPaths: " + err.Error())
	}
	return nil
}

func parseCORS(root object, cfg *Config) error {
	raw, present := root["cors"]
	if !present {
		return nil
	}
	cors, _ := raw.(object)
	cfg.AllowedOrigins, _ = stringList(cors["allowedOrigins"])
	if len(cfg.AllowedOrigins) == 0 || slices.ContainsFunc(cfg.AllowedOrigins, func(o string) bool { return !isExactOrigin(o) }) {
		return invalid(`cors.allowedOrigins must be a non-empty array of exact http(s) origins (no "*", path or trailing slash)`)
	}
	return nil
}

func parseTrustedProxies(root object, cfg *Config) error {
	raw, present := root["trustedProxies"]
	if !present {
		return nil
	}
	entries, ok := stringList(raw)
	for _, entry := range entries {
		prefix, valid := parseTrustedProxy(entry)
		ok = ok && valid
		cfg.TrustedProxies = append(cfg.TrustedProxies, prefix)
	}
	if !ok {
		return invalid(`trustedProxies must be an array of "IP" or "IP/prefix" strings (IPv4 /24 or narrower, IPv6 /64 or narrower, no IPv4-mapped IPv6)`)
	}
	return nil
}

func parseUpstream(root object, cfg *Config) error {
	cfg.Upstream.AllowedPorts = PortRange{1, 65535}
	raw, present := root["upstream"]
	if !present {
		return nil
	}
	upstream, ok := raw.(object)
	if !ok {
		return invalid("upstream must be an object when present")
	}
	if raw, present := upstream["allowedCidrs"]; present {
		entries, ok := stringList(raw)
		for _, entry := range entries {
			prefix, valid := netrange.Parse(entry)
			ok = ok && valid
			cfg.Upstream.AllowedCIDRs = append(cfg.Upstream.AllowedCIDRs, prefix)
		}
		if !ok || len(entries) == 0 {
			return invalid(`upstream.allowedCidrs must be a non-empty array of "IP" or "IP/prefix" strings`)
		}
	}
	if raw, present := upstream["allowedPorts"]; present {
		ports, _ := raw.(object)
		low, okLow := integer(ports["min"])
		high, okHigh := integer(ports["max"])
		if !okLow || !okHigh || low < 1 || high > 65535 || low > high {
			return invalid("upstream.allowedPorts must be { min, max } integers within 1-65535 with min <= max")
		}
		cfg.Upstream.AllowedPorts = PortRange{low, high}
	}
	return nil
}

func parseBFF(root object, cfg *Config) error {
	raw, present := root["bff"]
	if !present {
		return nil
	}
	bff, ok := raw.(object)
	if !ok {
		return invalid("bff must be an object when present")
	}
	if raw, present := bff["token"]; present {
		token, ok := raw.(string)
		notVisibleASCII := func(r rune) bool { return r < 0x21 || r > 0x7e }
		if !ok || len(token) < 32 || len(token) > 256 || strings.ContainsFunc(token, notVisibleASCII) {
			return invalid("bff.token must be 32 to 256 visible ASCII characters (no spaces)")
		}
		cfg.BFFToken = token
	}
	return nil
}

func parsePort(root object, cfg *Config) error {
	if raw, present := root["port"]; present {
		port, ok := number(raw)
		if !ok {
			return invalid("port must be a number when present")
		}
		cfg.Port = port
	}
	return nil
}

func parseDocs(root object, cfg *Config) error {
	raw, present := root["docs"]
	if !present {
		return nil
	}
	docs, ok := raw.(object)
	if !ok {
		return invalid("docs must be an object when present")
	}
	enabled, ok := docs["enabled"].(bool)
	if !ok {
		return invalid("docs.enabled must be a boolean")
	}
	if !enabled {
		return nil
	}
	out := &Docs{TryItOut: true}
	if raw, present := docs["title"]; present {
		if out.Title, _ = raw.(string); !lengthBetween(out.Title, 1, docsMaxText) {
			return invalid(fmt.Sprintf("docs.title must be a non-empty string of at most %d characters when present", docsMaxText))
		}
	}
	if raw, present := docs["tryItOut"]; present {
		if out.TryItOut, ok = raw.(bool); !ok {
			return invalid("docs.tryItOut must be a boolean")
		}
	}
	requireAuth := false
	if raw, present := docs["requireAuth"]; present {
		if requireAuth, ok = raw.(bool); !ok {
			return invalid("docs.requireAuth must be a boolean")
		}
	}
	if raw, present := docs["basicAuth"]; present {
		basicAuth, _ := raw.(object)
		username, _ := basicAuth["username"].(string)
		password, _ := basicAuth["password"].(string)
		if !lengthBetween(username, 1, docsMaxAuthLength) || strings.Contains(username, ":") {
			return invalid(fmt.Sprintf(`docs.basicAuth.username must be a non-empty string of at most %d characters without ":"`, docsMaxAuthLength))
		}
		if !lengthBetween(password, docsMinPasswordLength, docsMaxAuthLength) {
			return invalid(fmt.Sprintf("docs.basicAuth.password must be a string of %d to %d characters", docsMinPasswordLength, docsMaxAuthLength))
		}
		out.BasicAuth = &BasicAuth{username, password}
	} else if requireAuth {
		// 비밀이 빠졌을 때 운영 문서가 인증 없이 열리지 않게 한다.
		return invalid("docs.basicAuth is required when docs.requireAuth is true")
	}

	services, _ := docs["services"].([]any)
	if len(services) == 0 || len(services) > docsMaxServices {
		return invalid(fmt.Sprintf("docs.services must be a non-empty array of at most %d entries when docs is enabled", docsMaxServices))
	}
	for _, raw := range services {
		service, _ := raw.(object)
		name, _ := service["name"].(string)
		path, _ := service["url"].(string)
		if !lengthBetween(name, 1, docsMaxText) {
			return invalid(fmt.Sprintf("docs.services[].name must be a non-empty string of at most %d characters", docsMaxText))
		}
		if !isGatewayPath(path) {
			return invalid(`docs.services[].url must be a gateway path starting with "/" (no "//", scheme, host, backslash or whitespace)`)
		}
		out.Services = append(out.Services, DocsService{name, path})
	}
	cfg.Docs = out
	return nil
}

func stringList(raw any) ([]string, bool) {
	list, ok := raw.([]any)
	out := make([]string, 0, len(list))
	for _, item := range list {
		text, isString := item.(string)
		ok = ok && isString
		out = append(out, text)
	}
	return out, ok
}

func number(raw any) (float64, bool) {
	text, ok := raw.(json.Number)
	if !ok {
		return 0, false
	}
	value, _ := strconv.ParseFloat(string(text), 64) // 범위를 넘으면 JavaScript 처럼 ±Inf 다
	return value, true
}

// integer 는 Number.isSafeInteger 를 통과하는 값만 받는다.
func integer(raw any) (int, bool) {
	value, ok := number(raw)
	return int(value), ok && value == math.Trunc(value) && math.Abs(value) <= maxSafeInteger
}

func limit(raw any) (Limit, bool) {
	policy, _ := raw.(object)
	ttl, okTTL := integer(policy["ttlSeconds"])
	count, okCount := integer(policy["limit"])
	return Limit{ttl, count}, okTTL && okCount && ttl > 0 && count > 0
}

// lengthBetween 은 JavaScript 의 length(UTF-16 단위)로 센다.
func lengthBetween(text string, low, high int) bool {
	n := len(utf16.Encode([]rune(text)))
	return low <= n && n <= high
}

// isGatewayPath 는 외부 호스트를 가리킬 수 없는 게이트웨이 기준 경로만 받는다.
func isGatewayPath(path string) bool {
	return strings.HasPrefix(path, "/") && !strings.Contains(path, "//") &&
		!strings.ContainsFunc(path, func(r rune) bool { return r == '\\' || r < 0x20 || r == 0x7f || js.IsSpace(r) })
}

// parseTrustedProxy 는 X-Forwarded-For 를 믿을 프록시를 읽는다. 특정 호스트만 적게 하려고 넓은 대역을 거부한다.
// IPv4-mapped IPv6 는 좁은 IPv6 대역처럼 보이면서 IPv4 전체를 덮을 수 있어 거부한다.
func parseTrustedProxy(entry string) (netip.Prefix, bool) {
	host, _, _ := strings.Cut(entry, "/")
	prefix, ok := netrange.Parse(entry)
	if !ok {
		return prefix, false
	}
	addr := netip.MustParseAddr(host)
	if addr.Is4() {
		return prefix, prefix.Bits() >= 96+24
	}
	return prefix, prefix.Bits() >= 64 && !strings.Contains(host, ".") && !strings.HasPrefix(addr.String(), "::ffff:")
}

// isExactOrigin 은 브라우저가 Origin 헤더에 싣는 모양(`scheme://host[:port]`)과 정확히 같은 값만 받는다.
// NestJS 의 `new URL(value).origin === value` 와 같은 결과다.
func isExactOrigin(value string) bool {
	host, isHTTPS := strings.CutPrefix(value, "https://")
	defaultPort := "443"
	if !isHTTPS {
		var isHTTP bool
		if host, isHTTP = strings.CutPrefix(value, "http://"); !isHTTP {
			return false
		}
		defaultPort = "80"
	}
	if i := strings.LastIndexByte(host, ':'); i > strings.LastIndexByte(host, ']') {
		port := host[i+1:]
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || strconv.FormatUint(n, 10) != port || port == defaultPort {
			return false
		}
		host = host[:i]
	}
	if inner, ok := strings.CutPrefix(host, "["); ok {
		inner, ok = strings.CutSuffix(inner, "]")
		addr, err := netip.ParseAddr(inner)
		if !ok || err != nil || !addr.Is6() || addr.Zone() != "" {
			return false
		}
		canonical := addr.String()
		if addr.Is4In6() { // 브라우저는 점 표기를 쓰지 않는다
			b := addr.As16()
			canonical = fmt.Sprintf("::ffff:%x:%x", int(b[12])<<8|int(b[13]), int(b[14])<<8|int(b[15]))
		}
		return inner == canonical
	}
	return !strings.Contains(host, ":") && js.ValidURLHost(host) &&
		!strings.ContainsFunc(host, func(r rune) bool { return r >= 0x80 || (r >= 'A' && r <= 'Z') })
}
