# Expo Spo Server

박람회 생성 도우미 "스포"의 백엔드 서버입니다. 현재는 초기 프로젝트 구성 단계입니다.

## 개발 환경

- JDK 21, Kotlin 2.3.21, Spring Boot 4.1.1, Gradle 9.7.1 (Expo-Report-Server와 같은 버전)
- PostgreSQL 17.6, Docker Compose v2
- Spring MVC, Validation, Security(JWT), Actuator, Flyway, RestClient

## 로컬 실행

```bash
cp .env.example .env
# JWT_PUBLIC_KEY: 로컬 Expo-User-Server의 JWT_PRIVATE_KEY에서 공개키를 뽑아 넣는다(비어 있으면 기동 실패)
#   openssl pkey -in user-private.pem -pubout | awk 'NF {printf "%s\\n", $0}'
chmod 600 .env
docker compose up -d --wait
./gradlew bootRun
```

- 서버는 `http://127.0.0.1:8085`, DB는 `127.0.0.1:35433`에 뜹니다. 둘 다 루프백에만 바인딩됩니다.
- 헬스체크: `curl http://127.0.0.1:8085/actuator/health` → `{"status":"UP"}`
- 설정은 `application.yaml` 하나로 관리하고 환경별 값은 환경 변수로 넣습니다. `.env`는 로컬에서만 읽습니다.
- 기본 설정은 로컬 Compose PostgreSQL에만 접속합니다. Eureka 클라이언트는 아직 의존성에 없어 서비스 등록을 하지 않습니다.
- `/spo/**`는 관리자(`ROLE_ADMIN`) JWT가 필요합니다. `/actuator/health`, `/actuator/prometheus`만 토큰 없이 열리고 그 밖의 경로는 거절합니다.
- 오류 응답은 `{"status": 409, "message": "..."}` 한 가지 형식입니다.
- Expo·Form 내부 API 연결(`EXPO_SERVICE_URL`·`EXPO_INTERNAL_TOKEN`, `FORM_SERVICE_URL`·`FORM_INTERNAL_TOKEN`)은 선택입니다. 둘 다 비우면 기동하고 그 서비스 호출만 503이며, 하나만 넣으면 기동에 실패합니다. 상대 서비스 오류·타임아웃은 502로 나갑니다.
- 로그는 stdout에 JSON 한 줄씩 나옵니다(Expo 서비스 공통 형식). 요청 1건당 접근 로그 1줄이 `module=HttpAccess`로 남습니다.
- `.env.example`의 계정은 로컬 전용입니다. 실제 비밀값은 커밋하지 않습니다.

## DB 마이그레이션

Flyway가 기동 시 `src/main/resources/db/migration`의 스크립트를 전용 `spo` 스키마에 적용합니다.
스키마가 없으면 Flyway가 만들고 이력 테이블(`spo.flyway_schema_history`)도 같은 스키마에 둡니다.

## 검증

```bash
# CI와 같은 검증 (PostgreSQL이 실행 중이어야 함)
./gradlew build ktlintCheck spotlessCheck --no-daemon
# 포맷 수정
./gradlew spotlessApply
# DB 중지 (데이터 볼륨 유지)
docker compose down
```
