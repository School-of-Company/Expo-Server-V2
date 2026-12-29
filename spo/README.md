# spo

박람회 생성 도우미 "스포"의 서버입니다. Expo와 Form의 내부 API를 호출해 박람회 생성을 돕습니다.

## 기술 스택

Kotlin 2.3.21, Spring Boot 4.1.1, JDK 21, PostgreSQL, Flyway

## 로컬 실행

```bash
cp .env.example .env
chmod 600 .env
docker compose up -d --wait   # PostgreSQL(35433)
./gradlew bootRun             # 8085
```

- Flyway가 기동할 때 전용 `spo` 스키마에 마이그레이션을 적용합니다.
- `/spo/**`는 관리자(`ROLE_ADMIN`) JWT가 필요합니다. `/actuator/health`와 `/actuator/prometheus`만 토큰 없이 열립니다.

## 테스트

```bash
./gradlew build ktlintCheck spotlessCheck --no-daemon   # CI와 같은 검증
./gradlew spotlessApply                                   # 포맷 수정
```

테스트는 PostgreSQL이 떠 있어야 합니다.

## 환경 변수

`.env.example`을 `.env`로 복사해 채웁니다. 각 값의 설명은 `.env.example`의 주석에 있습니다.

- `JWT_PUBLIC_KEY`가 비어 있으면 기동에 실패합니다. 로컬 User의 `JWT_PRIVATE_KEY`에서 공개키를 뽑아 넣습니다.

  ```bash
  openssl pkey -in user-private.pem -pubout | awk 'NF {printf "%s\\n", $0}'
  ```

- Expo와 Form 연결(`*_SERVICE_URL`, `*_INTERNAL_TOKEN`)은 선택입니다. 둘 다 비우면 기동하고 그 호출만 503입니다. 하나만 넣으면 기동에 실패합니다.
