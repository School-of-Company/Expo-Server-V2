# form

신청 문항을 담당합니다. 박람회 신청 폼과 설문, 설문 답변 제출과 경품 추첨을 처리합니다.

## 기술 스택

TypeScript, NestJS 11, TypeORM, PostgreSQL, Kafka

## 로컬 실행

```bash
cp .env.example .env
pnpm install
docker compose up -d   # PostgreSQL(5432), Kafka(9092)
pnpm run start:dev
```

개발에서는 엔티티에 맞춰 스키마가 자동으로 바뀝니다. 운영에서는 마이그레이션으로만 바꿉니다.

```bash
pnpm migration:run                                         # 적용
pnpm migration:generate src/database/migrations/<이름>     # 엔티티를 바꾼 뒤 생성
```

## 테스트

```bash
pnpm run lint               # xo
pnpm test                   # 단위 테스트
pnpm run test:integration   # 통합 테스트
pnpm run test:e2e           # e2e 테스트
```

## 환경 변수

`.env.example`을 `.env`로 복사해 채웁니다. 각 값의 설명은 `.env.example`의 주석에 있습니다.

## 참고

- [운영 메모](docs/operations.md): 마이그레이션, 설문 답변 제출 복구, 박람회 프로젝션, 내부 API, 로그 형식
- [신청 폼 답변 계약](docs/program-form-answer-contract.md)
- 부하 테스트는 [`load-test/`](load-test)에 있습니다.
