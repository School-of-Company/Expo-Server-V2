# notification

문자 알림을 담당합니다. Kafka로 받은 발송 요청을 처리해 QR 안내, 신청 결과, 관리자 단체 문자를 보냅니다.

## 기술 스택

TypeScript, NestJS 11, Kafka, Redis

## 로컬 실행

```bash
cp .env.example .env
pnpm install
docker compose up -d   # Redis(6379), Kafka(9092)
pnpm run start:dev
```

## 테스트

```bash
pnpm run ci        # CI와 같은 검증 (린트, 타입 검사, 단위·e2e 테스트, 빌드)
pnpm test          # 단위 테스트
pnpm run test:e2e  # e2e 테스트
pnpm run test:integration   # 실제 Kafka·Redis를 쓰는 통합 테스트
```

단위 테스트와 e2e 테스트는 Kafka, Redis, 문자 발송을 모두 가짜로 대체하므로 실행 중인 서비스가 필요 없습니다.

## 환경 변수

`.env.example`을 `.env`로 복사해 채웁니다. 각 값의 설명은 `.env.example`의 주석에 있습니다.

## 참고

- [이벤트와 설정](docs/events-and-config.md)
- [메트릭](docs/metrics.md)
- [Swagger API 문서](docs/swagger.md)
