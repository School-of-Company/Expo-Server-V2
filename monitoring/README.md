# monitoring

모니터링 도구를 모아 둔 폴더입니다.

| 폴더 | 내용 |
| --- | --- |
| [`digest-rs`](digest-rs) | Prometheus, Grafana, Loki를 읽어 일일·주간 요약을 Discord로 보내는 도구 (Rust) |
| `dev` | 요약 도구의 동등성 검증 스크립트 |
| [`tempo`](tempo) | 분산 trace 저장소 Grafana Tempo와 Alloy·Grafana 연결 설정 (서버에 손으로 적용) |
| [`alerting`](alerting) | 처리하지 못한 예외를 Grafana 알림으로 Discord에 보내는 설정 (Expo-Monitoring에 커밋해 적용) |

## 기술 스택

Rust, Docker

## 로컬 실행

```bash
cd digest-rs
cargo run -- once daily --dry-run   # 전송 없이 미리보기
cargo run -- serve                  # 스케줄러
```

컨테이너로 띄울 때는 이 폴더에서 실행합니다.

```bash
docker compose -f docker-compose.digest-rs.yml up -d --build digest-rs
```

## 테스트

```bash
cd digest-rs
cargo test
```

## 참고

- [digest-rs 설명](digest-rs/README.md)
- [Tempo 적용 방법](tempo/README.md)
- [오류 알림 적용 방법](alerting/README.md)
