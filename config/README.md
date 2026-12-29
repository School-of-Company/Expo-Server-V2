# config

설정 서버입니다. 각 서비스의 설정 파일(`configs/`)과 Vault의 비밀 값을 합쳐 서비스에 내려 줍니다.

## 기술 스택

TypeScript, NestJS 11, Node.js 26 이상, HashiCorp Vault

## 로컬 실행

```bash
cp .env.example .env
npm ci
docker compose up -d vault   # Vault(8200)
npm run start:dev            # 3000
```

## 테스트

```bash
npm run ci        # CI와 같은 검증 (린트, 타입 검사, 단위·e2e 테스트, 빌드)
npm test          # 단위 테스트
npm run test:e2e  # e2e 테스트
```

## 환경 변수

`.env.example`을 `.env`로 복사해 채웁니다. 각 값의 설명은 `.env.example`의 주석에 있습니다.

## 참고

- [서비스별 설정](docs/service-configs.md)
- [설정 조회 인증](docs/config-access-auth.md)
- [내부 토큰](docs/internal-token.md), [JWT 서명 키](docs/jwt-signing-key.md)
- [메트릭 규칙](docs/metrics-convention.md)
