// Package config 는 시작할 때 필요한 환경 변수와 Config 서버의 설정을 읽는다.
// 계약은 NestJS 게이트웨이(gateway/src/bootstrap)와 같다. 환경 변수는 이 패키지와 main 에서만 읽는다.
package config

import (
	"time"

	"gateway-go/internal/auth"
	"gateway-go/internal/netrange"
)

// Config 는 검증을 마친 설정이다. 시작한 뒤에는 바뀌지 않는다.
// RateLimit, AllowedOrigins, TrustedProxies, BFFToken(#136)과 Docs(#139)는 검증만 하고 아직 쓰지 않는다.
type Config struct {
	// Port 는 설정의 값 그대로다. 없으면 0 이다. 실제 포트는 ListenPort 가 정한다.
	Port         float64
	JWTPublicKey string
	Eureka       Eureka
	// Prefixes 는 경로 접두사에서 Eureka 앱 이름을 찾는 표다.
	Prefixes    map[string]string
	RateLimit   RateLimit
	PublicPaths auth.PublicPaths
	// Docs 는 없거나 꺼져 있으면 nil 이다.
	Docs *Docs
	// AllowedOrigins 가 nil 이면 CORS 응답과 Origin 검사를 하지 않는다.
	AllowedOrigins []string
	TrustedProxies netrange.Set
	// BFFToken 은 비밀이다. 로그와 오류에 싣지 않는다.
	BFFToken string
	Upstream Upstream
}

type Eureka struct {
	ServiceURLs    []string
	RequestTimeout time.Duration
	// Heartbeat 마다 등록을 갱신한다. Eureka 는 Lease 동안 갱신이 없으면 등록을 지운다.
	Heartbeat, Lease time.Duration
}

type Limit struct{ TTLSeconds, Limit int }

// RateLimit 에서 nil 인 항목은 설정에 없는 제한이다.
type RateLimit struct {
	Default                                  Limit
	SMS, Survey, ParticipantAuthCode, Signin *Limit
}

// Upstream 은 Eureka 가 알려 준 인스턴스 중 요청을 보내도 되는 대상을 정한다.
type Upstream struct {
	// AllowedCIDRs 가 nil 이면 대역을 제한하지 않는다(로컬 개발).
	AllowedCIDRs netrange.Set
	AllowedPorts PortRange
}

type PortRange struct{ Min, Max int }

type Docs struct {
	Title    string
	Services []DocsService
	// BasicAuth 는 비밀이다. nil 이면 문서를 인증 없이 연다.
	BasicAuth *BasicAuth
	TryItOut  bool
}

type DocsService struct{ Name, URL string }

type BasicAuth struct{ Username, Password string }
