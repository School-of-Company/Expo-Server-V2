# alerting

서비스에서 처리하지 못한 예외가 나면 Grafana가 Discord로 알림을 보내는 설정입니다(#114). CI와 배포 워크플로는 이 폴더를 쓰지 않습니다. 운영자가 서버에 손으로 적용합니다.

흐름: 서비스 ERROR 로그 → Alloy → Loki → Grafana 알림 규칙 → Discord

## 파일

| 파일 | 내용 | 적용 위치 |
| --- | --- | --- |
| `contact-points.yml` | Discord contact point `expo-discord-errors`와 메시지 템플릿 | Grafana `provisioning/alerting/` |
| `rules.yml` | 알림 규칙 `ExpoServiceError`. 1분 동안 ERROR 로그가 1건 이상이면 울립니다. 규칙 안의 알림 정책으로 묶습니다 | Grafana `provisioning/alerting/` |

## 필요한 환경 변수

| 이름 | 위치 | 내용 |
| --- | --- | --- |
| `ERROR_ALERT_DISCORD_WEBHOOK_URL` | Grafana 컨테이너 env | Discord webhook URL. 값은 GitHub 저장소 secret `ERROR_ALERT_DISCORD_WEBHOOK_URL`과 같습니다. 팀 secret 저장소에서 가져옵니다. git에 쓰지 않습니다. |

## 규칙 내용

- 쿼리: `{level="ERROR"}` 로그를 JSON으로 읽고 `service`, `exception`, `path`, `error` 라벨로 셉니다. `traceId`는 요청마다 다르므로 라벨에 넣지 않습니다. traceId는 샘플 로그 줄에서 봅니다.
  - `exception`: `stack_trace`의 첫 토큰(예외 클래스).
  - `path`: 접근 로그 `<METHOD> <path> status: <code>`의 경로.
  - `error`: 예외 클래스. 없으면 메시지 앞 120자이고 숫자는 `N`으로 바꿉니다. 알림의 sample 줄입니다.
  - `/surveys/qr/<token>`의 토큰은 `***`로 가립니다.
- 제외: `ExternalServiceUnavailableException`, `ProgramFormReservationUnavailableException`. 의존 서비스 장애로 예상되는 오류이며 form의 이전 필터도 무시했습니다.
- 묶음: `notification_settings`의 `group_by: [service, error]`. 같은 오류는 Discord 메시지 하나로 묶입니다. `group_wait` 30s, `group_interval` 1m이므로 같은 오류는 1분에 한 번까지만 옵니다(이전 Dicoshot 60초 제한과 같음). 계속 같은 상태면 `repeat_interval` 1h마다 다시 옵니다.
- 서버의 알림 정책 트리는 바꾸지 않습니다. 규칙 안의 정책(simplified routing)만 씁니다.
- 해결 메시지는 보내지 않습니다(`disableResolveMessage: true`).

## 적용 순서

1. Grafana 컨테이너 env에 `ERROR_ALERT_DISCORD_WEBHOOK_URL`을 넣습니다.
2. Loki 데이터소스의 uid를 확인합니다.

   ```bash
   curl -s -u <admin>:<password> http://<grafana-host>:3000/api/datasources | jq '.[] | {name, type, uid}'
   ```

3. `rules.yml`의 `datasourceUid: loki`를 실제 Loki uid로 바꿉니다.
4. 두 파일을 Grafana의 `provisioning/alerting/`에 복사하고 Grafana 컨테이너를 다시 만듭니다(env를 바꿨으므로 재시작만으로는 부족합니다).
5. Alerting → Alert rules에서 `Expo/expo-errors/ExpoServiceError`가 Normal인지 봅니다. Contact points → `expo-discord-errors` → Test로 Discord에 메시지가 오는지 봅니다.
6. Explore에서 `rules.yml`의 `expr`를 실행해 라벨이 나오는지 봅니다. Loki 라벨이 `level`이 아니면 선택자를 바꿉니다.

## 되돌리기

provisioning 파일을 지우기만 하면 규칙이 남을 수 있습니다. 파일 내용을 아래로 바꾸고 Grafana를 재시작한 뒤 파일을 지웁니다.

```yaml
apiVersion: 1
deleteRules:
  - orgId: 1
    uid: expo-service-error
deleteContactPoints:
  - orgId: 1
    uid: expo-discord-errors
deleteTemplates:
  - orgId: 1
    name: expo-error-discord
```
