# attendance

출석을 담당합니다. 박람회 입장·퇴장 스캔, 프로그램 출석, 현장 종이 QR을 처리합니다.

## 기술 스택

Kotlin 2.3.21, Spring Boot 4.1.1, JDK 21, PostgreSQL, Kafka, Flyway

## 로컬 실행

```bash
cp .env.example .env          # 토큰은 32자 이상
docker compose up -d          # PostgreSQL(15434)
set -a; . ./.env; set +a
./gradlew bootRun             # 8080
```

스키마는 Flyway가 기동할 때 맞춥니다.

## 테스트

```bash
./gradlew build ktlintCheck spotlessCheck --no-daemon   # CI와 같은 검증
./gradlew spotlessApply                                   # 포맷 수정
```

성능 지표는 따로 잽니다. 결과는 `build/perf-metrics/*.json`에 쌓이고 상한은 `perf/limits.json`에 있습니다.

```bash
./gradlew perfTest && perf/summary.sh   # Docker 필요
```

## 환경 변수

`.env.example`을 `.env`로 복사해 채웁니다. 각 값의 설명은 `.env.example`의 주석에 있습니다.

## 참고

- [서비스 간 계약](docs/service-contracts.md)
- [스캔 권한과 박람회 서비스 장애](docs/scan-authorization.md)
- 헬스 체크: `/actuator/health`, `/actuator/health/liveness`, `/actuator/health/readiness`
