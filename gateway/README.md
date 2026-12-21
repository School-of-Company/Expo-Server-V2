# gateway

모든 요청의 입구입니다. 인증, 서비스 라우팅과 프록시, 요청 수 제한, 통합 API 문서를 담당합니다.

## 기술 스택

TypeScript, NestJS 11, Node.js 26 이상

## 로컬 실행

```bash
cp .env.example .env
npm ci
npm run start:dev
```

라우팅과 공개 경로 설정은 config 서버에서 받아 옵니다(`CONFIG_SERVER_URL`). `docker compose up -d`는 로컬 확인용 Prometheus(9090)와 Grafana(3001)를 띄웁니다.

## 테스트

```bash
npm run ci        # CI와 같은 검증 (린트, 타입 검사, 단위·e2e 테스트, 빌드)
npm test          # 단위 테스트
npm run test:e2e  # e2e 테스트
```

## 환경 변수

`.env.example`을 `.env`로 복사해 채웁니다. 각 값의 설명은 `.env.example`의 주석에 있습니다.

## 참고

- [Gateway 설정](docs/configuration.md): SMS 요청 수 제한, 클라이언트 IP(`trustedProxies`), 참가자 쿠키·CORS·CSRF, 통합 API 문서
- 부하 테스트는 [`load-test/`](load-test)에 있습니다.
