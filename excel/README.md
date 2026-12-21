# excel

엑셀 내보내기를 담당합니다. User, Application, Expo, Attendance, Form의 내부 API에서 데이터를 받아 엑셀 파일로 만듭니다. 자체 DB는 없습니다.

## 기술 스택

Kotlin 2.3.21, Spring Boot 4.1.1, JDK 21, Apache POI

## 로컬 실행

```bash
cp .env.example .env
./gradlew bootRun    # 8083
```

데이터를 주는 서비스들이 먼저 떠 있어야 합니다. 서비스마다 기본 포트가 8080이라, 로컬에서는 `.env.example`에 적힌 포트로 나눠 띄웁니다.

## 테스트

```bash
./gradlew build ktlintCheck spotlessCheck --no-daemon   # CI와 같은 검증
./gradlew spotlessApply                                   # 포맷 수정
```

## 환경 변수

`.env.example`을 `.env`로 복사해 채웁니다. 각 값의 설명은 `.env.example`의 주석에 있습니다.

- `JWT_PUBLIC_KEY`가 비어 있으면 기동에 실패합니다. User의 서명 키에서 뽑은 공개키를 넣습니다.
- User, Application, Expo의 주소와 토큰은 필수입니다. Attendance와 Form은 선택이며, 비우면 해당 다운로드만 503입니다.
