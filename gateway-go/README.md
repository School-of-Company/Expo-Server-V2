# gateway-go

`gateway`(NestJS)를 대신할 Go 게이트웨이입니다. 환경 변수, 포트, config 서버 응답, 상태 코드, 응답 본문이 `gateway`와 같습니다.

> **아직 배포하면 안 됩니다.** 요청 수 제한이 없습니다(#136). Eureka 등록과 정상 종료(#137), 추적과 메트릭(#138), API 문서의 인증(#139)도 없습니다. 배포 워크플로도 일부러 두지 않았습니다.

## 기술 스택

Go 1.27, 표준 라이브러리만 사용

## 로컬 실행

```bash
CONFIG_SERVER_URL=http://localhost:4000 PROFILE=local go run .
```

| 환경 변수 | 설명 |
|---|---|
| `CONFIG_SERVER_URL` | 필수. config 서버 주소. 10초 안에 답이 없으면 종료 코드 1로 끝납니다 |
| `PROFILE` | 필수. 없으면 `NODE_ENV`를 씁니다 |
| `CONFIG_SERVER_PASSWORD` | config 서버의 Basic 인증 비밀번호 |
| `PORT` | 없으면 설정의 `port`, 그것도 없으면 3000 |

## 테스트

```bash
gofmt -l .            # 출력이 없어야 합니다
go vet ./...
go test -race ./...
```

## 패키지

| 패키지 | 하는 일 |
|---|---|
| `main.go` | 시작 순서. 환경 변수, 설정, Eureka, 서버를 잇습니다 |
| `internal/gateway` | 요청 처리 단계의 순서(`gateway.go`)와 프록시(`proxy.go`) |
| `internal/request` | 요청을 한 번 해석한 값 `View`, 차단 경로 판정 |
| `internal/auth` | 공개 경로 판정, JWT 검증 |
| `internal/upstream` | 인스턴스 선택, Eureka 답 캐시, 보내도 되는 주소 정책 |
| `internal/eureka` | Eureka REST 클라이언트 |
| `internal/config` | 환경 변수와 config 서버 응답 검증 |
| `internal/respond` | 게이트웨이가 직접 만드는 JSON 응답 |
| `internal/netrange`, `internal/js` | IP 대역 비교, JavaScript와 같은 공백 규칙 |

## 다음 이슈를 더하는 자리

단계는 `func(..., next http.Handler) http.Handler` 모양이고 순서는 `gateway.New` 한 곳에만 있습니다.

| 이슈 | 자리 |
|---|---|
| #136 요청 제한, CORS, 클라이언트 IP | `gateway.New`에서 `enter`와 `auth.Require` 사이. 프록시 응답에 붙일 헤더는 `response.WriteHeader`에서 씁니다. 미리 넣으면 서비스가 1xx를 보낼 때 지워집니다. 설정은 `Config.RateLimit`, `AllowedOrigins`, `TrustedProxies`, `BFFToken`에 이미 있습니다 |
| #137 등록, 재시도, 격리, 제한 시간, 정상 종료 | 등록은 `eureka.Client`, 종료는 `main.go`의 `run`, 나머지는 `upstream.Balancer`와 `proxy.go`의 `forward`, `newTransport` |
| #138 로그, 메트릭, 추적 | `gateway.New`에서 `enter` 바로 안쪽. 앱과 인스턴스는 `request.View`의 `App`, `Target`에 있습니다 |
| #139 API 문서 | `gateway.New`에서 #136의 요청 제한과 `auth.Require` 사이. 문서 요청은 `Authorization: Basic`을 쓰므로 `auth.Require` 뒤에 두면 401이 됩니다. 자격 증명이 맞으면 `Authorization`을 지우고 JWT 검사를 건너뜁니다. 설정은 `Config.Docs`에 있습니다 |

## 코드 규칙

- 경로와 쿼리는 `request.View`에서만 읽습니다. `r.URL`을 다시 해석하면 차단, 인증, 라우팅이 서로 다른 경로를 볼 수 있습니다.
- 신원 헤더는 `proxy.go`의 `rewrite` 마지막에서만 씁니다.
- config 응답, 토큰, 키를 로그나 오류에 싣지 않습니다. 경로와 쿼리도 로그에 싣지 않습니다.
- 구현이 하나뿐인 인터페이스를 만들지 않습니다. 바꿔 끼울 것이 함수 하나면 함수를 받습니다(`upstream.LookupFunc`).
- 시간에 의존하는 테스트는 `testing/synctest`를 씁니다.
