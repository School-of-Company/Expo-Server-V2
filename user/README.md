# user

회원과 참가자를 담당합니다. 관리자 인증, 연수자와 일반 참가자, 참가자 세션, 입장 기록과 명찰 출력 큐를 처리합니다.

## 기술 스택

Kotlin 2.3.21, Spring Boot 4.1.1, JDK 21, PostgreSQL, Redis, Kafka, Flyway, QueryDSL

## 로컬 실행

```bash
cp .env.example .env
docker compose up -d          # PostgreSQL(15433), Redis(16380), Kafka(19092)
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

- `JWT_PRIVATE_KEY`는 액세스 토큰 서명 키입니다. 다른 서비스는 여기서 뽑은 공개키로 토큰을 검증합니다.
- `BOOTSTRAP_ADMIN_NICKNAME`은 빈 DB에서 첫 관리자를 만들 때만 씁니다.

## 참고

- [운영 메모](docs/operations.md): 첫 관리자 만들기, Swagger, 박람회 프로젝션, 방문일 등록 연계, 명찰 자동 출력 큐
