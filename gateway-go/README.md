# gateway-go

`gateway`(NestJS)를 대신할 Go 게이트웨이입니다. 환경 변수, 포트, config 서버 응답, 상태 코드, 응답 본문이 `gateway`와 같습니다.

> **아직 배포하면 안 됩니다.** 요청 수 제한이 없습니다(#136). 추적과 메트릭(#138), API 문서의 인증(#139)도 없습니다. 배포 워크플로도 일부러 두지 않았습니다.

## 기술 스택

Go 1.27, 표준 라이브러리만 사용

## 로컬 실행

```bash
CONFIG_SERVER_URL=http://localhost:4000 PROFILE=local INSTANCE_HOSTNAME=localhost INSTANCE_IP_ADDR=127.0.0.1 go run .
```

| 환경 변수 | 설명 |
|---|---|
| `CONFIG_SERVER_URL` | 필수. config 서버 주소. 10초 안에 답이 없으면 종료 코드 1로 끝납니다 |
| `PROFILE` | 필수. 없으면 `NODE_ENV`를 씁니다 |
| `INSTANCE_HOSTNAME`, `INSTANCE_IP_ADDR` | 필수. Eureka에 등록할 이 게이트웨이의 주소 |
| `CONFIG_SERVER_PASSWORD` | config 서버의 Basic 인증 비밀번호 |
| `PORT` | 없으면 설정의 `port`, 그것도 없으면 3000 |

등록할 Eureka가 떠 있어야 합니다. 등록에 실패하면 종료 코드 1로 끝납니다.

## 장애 대응

| 상황 | 동작 |
|---|---|
| 인스턴스에 연결하지 못함 (2초 제한) | 그 인스턴스를 10초 동안 고르지 않습니다. 그 뒤에는 요청 하나로 확인하고, 연결되면 다시 씁니다. 모두 격리됐으면 격리를 무시합니다. 본문이 없는 요청만 다른 인스턴스로 한 번 더 보내고, 그래도 안 되면 502 |
| 본문을 다 받은 뒤 서비스가 60초 동안 멈춤 | 504. 응답을 시작했으면 양쪽 연결을 닫습니다. 계속 보내는 SSE와 다운로드는 끊지 않습니다 |
| 클라이언트가 60초 동안 응답을 받아 가지 않음 | 양쪽 연결을 닫습니다. 요청 본문도 다 보내지 않았으면 300초 제한에서 닫습니다. 서비스 장애가 아니므로 오류 로그를 남기지 않습니다 |
| 클라이언트가 300초 안에 요청을 다 보내지 못함 | 408 |
| 인스턴스 하나에 진행 중인 요청이 512개(`upstream.MaxInFlight`) | 그 인스턴스를 건너뜁니다. 모두 찼으면 기다리지 않고 503. SSE도 한 자리를 씁니다 |
| 업로드 중에 서비스가 연결을 끊음 | 바로 502 |

연결한 뒤의 실패와 5xx 응답은 다시 보내지 않습니다. Go의 `http.Transport`는 재사용한 연결이 답 없이 끊기면 GET을 스스로 다시 보내는데, `exchange.received`가 이를 막습니다. 요청을 한 바이트도 쓰지 못한 연결만 `Transport`가 새 연결로 바꿉니다.

알려진 한계: 본문이 64KB를 넘거나 chunked인 요청은, Eureka를 조회하는 동안 클라이언트가 떠나도 서비스에 연결이 갈 수 있습니다.

## 준비 상태와 종료

- `GET /ready`와 `HEAD /ready`는 토큰 없이 답합니다. 평소에는 200 `{"status":"ok"}`, 종료 중에는 503입니다. Eureka 상태는 보지 않습니다. `/health`는 이전과 같습니다.
- 503은 **이미 열려 있던 연결**에서만 볼 수 있습니다. 종료를 시작하면 새 연결을 거부하기 때문입니다. 새로 연결하는 검사는 연결 거부를 받으며, 이것도 준비되지 않았다는 뜻입니다.
- SIGTERM, SIGINT, SIGHUP을 받으면 새 연결을 거부하고 Eureka 등록을 지웁니다. 진행 중인 요청은 끝까지 처리합니다. 열린 연결로 온 새 요청은 `Connection: close`를 붙여 처리합니다. 요청이 없는 연결은 100ms 뒤에 닫습니다. 헤더를 아직 다 보내지 않은 요청도 서비스로 가기 전이므로 함께 닫습니다.
- 8초가 지나면 남은 연결을 닫습니다. Eureka 해제는 모든 서버에 동시에 보내고 7초 안에 끝냅니다. 컨테이너의 종료 대기 시간은 10초 이상이어야 합니다.
- 다시 온 신호는 무시합니다. 종료 코드는 SIGTERM이면 143, SIGINT면 130, SIGHUP이면 129입니다. 컨테이너의 PID 1이면 0입니다.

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
| `internal/gateway` | 요청 처리 단계의 순서(`gateway.go`), 프록시(`proxy.go`), 요청 하나의 제한 시간과 본문과 자리(`exchange.go`), 정상 종료(`drain.go`) |
| `internal/request` | 요청을 한 번 해석한 값 `View`, 차단 경로 판정 |
| `internal/auth` | 공개 경로 판정, JWT 검증 |
| `internal/upstream` | 인스턴스 선택과 격리, 동시 요청 상한, Eureka 답 캐시, 보내도 되는 주소 정책 |
| `internal/eureka` | Eureka 조회(`client.go`), 등록과 갱신과 해제(`registration.go`) |
| `internal/config` | 환경 변수와 config 서버 응답 검증 |
| `internal/respond` | 게이트웨이가 직접 만드는 JSON 응답 |
| `internal/netrange`, `internal/js` | IP 대역 비교, JavaScript와 같은 공백 규칙 |

## 다음 이슈를 더하는 자리

단계는 `func(..., next http.Handler) http.Handler` 모양이고 순서는 `gateway.New` 한 곳에만 있습니다.

| 이슈 | 자리 |
|---|---|
| #136 요청 제한, CORS, 클라이언트 IP | `gateway.New`에서 `ready`와 `auth.Require` 사이. 프록시 응답에 붙일 헤더는 `response.WriteHeader`에서 씁니다. 미리 넣으면 서비스가 1xx를 보낼 때 지워집니다. 설정은 `Config.RateLimit`, `AllowedOrigins`, `TrustedProxies`, `BFFToken`에 이미 있습니다 |
| #138 로그, 메트릭, 추적 | `gateway.New`에서 `enter` 바로 안쪽, `ready` 바깥. 앱과 인스턴스는 `request.View`의 `App`, `Target`에 있습니다. 실패의 종류(본문 408과 400, 떠난 클라이언트, 502, 503, 504)는 `proxy.go`의 `fail`이 가립니다. Eureka 등록의 메타데이터는 `registration.go`에 더합니다 |
| #139 API 문서 | `gateway.New`에서 #136의 요청 제한과 `auth.Require` 사이. 문서 요청은 `Authorization: Basic`을 쓰므로 `auth.Require` 뒤에 두면 401이 됩니다. 자격 증명이 맞으면 `Authorization`을 지우고 JWT 검사를 건너뜁니다. 설정은 `Config.Docs`에 있습니다 |

## 코드 규칙

- 경로와 쿼리는 `request.View`에서만 읽습니다. `r.URL`을 다시 해석하면 차단, 인증, 라우팅이 서로 다른 경로를 볼 수 있습니다.
- 신원 헤더는 `proxy.go`의 `rewrite` 마지막에서만 씁니다.
- config 응답, 토큰, 키를 로그나 오류에 싣지 않습니다. 경로와 쿼리도 로그에 싣지 않습니다.
- 구현이 하나뿐인 인터페이스를 만들지 않습니다. 바꿔 끼울 것이 함수 하나면 함수를 받습니다(`upstream.LookupFunc`).
- 시간에 의존하는 테스트는 `testing/synctest`를 씁니다.
