# application

신청과 등록을 담당합니다. 박람회 사전등록과 현장 등록, 프로그램·연수 신청, 대기와 취소, 관리자 신청 현황을 처리합니다.

## 기술 스택

Kotlin 2.3.21, Spring Boot 4.1.1, JDK 21, PostgreSQL, Redis, Kafka, Flyway

## 로컬 실행

```bash
cp .env.example .env
docker compose up -d                              # PostgreSQL(25432), Redis(26379)
SPRING_PROFILES_ACTIVE=local ./gradlew bootRun    # 8080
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

- `APPLICATION_INTERNAL_TOKEN`은 이 서비스가 받는 내부 요청을 검증하는 값입니다. 다른 서비스로 보내는 토큰은 `APPLICATION_*_INTERNAL_TOKEN`으로 따로 넣습니다.
- Expo, Form, User, Attendance의 주소나 토큰이 비어 있으면 기동에 실패합니다.

## 참고

- [API 문서와 등록 완료 기준](docs/registration-completion.md)
- 기능별 설계와 계약은 [`docs/`](docs)에 있습니다.
