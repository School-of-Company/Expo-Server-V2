# expo

박람회 정보를 담당합니다. 박람회와 프로그램·연수 정의, 박람회별 기능 설정, 구성원 역할을 관리하고 변경 사항을 이벤트로 알립니다.

## 기술 스택

Kotlin 2.3.21, Spring Boot 4.1.1, JDK 21, PostgreSQL, Redis, Kafka, Flyway, QueryDSL

## 로컬 실행

```bash
cp .env.example .env
docker compose up -d          # PostgreSQL(15432), Redis(16379)
set -a; . ./.env; set +a
./gradlew bootRun             # 8080
```

스키마는 Flyway가 기동할 때 맞춥니다.

## 테스트

```bash
./gradlew build ktlintCheck spotlessCheck --no-daemon   # CI와 같은 검증
./gradlew spotlessApply                                   # 포맷 수정
```

테스트는 Docker가 필요합니다.

## 환경 변수

`.env.example`을 `.env`로 복사해 채웁니다. 각 값의 설명은 `.env.example`의 주석에 있습니다.

## 참고

- [박람회 변경 이벤트](docs/expo-change-events.md)
- [박람회 기능 설정](docs/expo-feature-settings.md)
- [구성원 역할](docs/expo-member-roles.md)
- [연수 신청 operationId·영수증·SMS 복구 운영](docs/training-operation-receipts.md)
