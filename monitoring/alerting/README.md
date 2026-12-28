# alerting

서비스에서 처리하지 못한 예외가 나면 Grafana가 Discord로 알림을 보내는 설정입니다(#114). 이 저장소의 CI와 배포 워크플로는 이 폴더를 쓰지 않습니다. 파일은 Expo-Monitoring 저장소의 `grafana/provisioning/alerting/`에 커밋해서 적용합니다.

흐름: 서비스 ERROR 로그 → Alloy → Loki → Grafana 알림 규칙 → Discord

## 파일

| 파일 | 내용 | 적용 위치 |
| --- | --- | --- |
| `expo-errors-contact-points.yml` | Discord contact point `expo-discord-errors`와 메시지 템플릿 | Expo-Monitoring `grafana/provisioning/alerting/` |
| `expo-errors-rules.yml` | 알림 규칙 `ExpoServiceError`. 1분 구간에 ERROR 로그가 1건 이상이면 울립니다. 규칙 안의 알림 정책으로 묶습니다 | Expo-Monitoring `grafana/provisioning/alerting/` |

Expo-Monitoring의 `grafana/provisioning/alerting/`에는 이미 `rules.yml`, `contact-points.yml`, `policies.yml`, `templates.yml`이 있습니다. 같은 이름으로 넣으면 기존 파일을 덮어쓰고, `policies.yml`이 찾는 `discord` 수신처가 없어져 Grafana가 시작하지 못합니다. 그래서 파일 이름 앞에 `expo-errors-`를 붙였습니다.

## 필요한 환경 변수

| 이름 | 위치 | 내용 |
| --- | --- | --- |
| `ERROR_ALERT_DISCORD_WEBHOOK_URL` | Grafana 프로세스 env(서버의 pm2) | Discord webhook URL. 비어 있으면 Grafana 전체가 시작하지 못합니다. 값은 GitHub 저장소 secret `ERROR_ALERT_DISCORD_WEBHOOK_URL`과 같습니다. 팀 secret 저장소에서 가져옵니다. git에 쓰지 않습니다. |

## 규칙 내용

- 쿼리: `{level="ERROR"}` 로그에서 `module="HttpAccess"` 접근 로그를 빼고, JSON으로 읽고 `service`, `exception`, `path`, `error` 라벨로 셉니다. `traceId`는 요청마다 다르므로 라벨에 넣지 않습니다. traceId는 샘플 로그 줄에서 봅니다.
  - `exception`: `stack_trace`의 첫 토큰(예외 클래스).
  - `path`: 접근 로그 `<METHOD> <path> status: <code>`의 경로.
  - `error`: 예외 클래스. 없으면 메시지 앞 120자이고 숫자는 `N`으로 바꿉니다. 알림의 sample 줄입니다.
  - `/surveys/qr/<token>`의 토큰은 `***`로 가립니다.
  - `error`를 만들기 전에 메시지에서 이메일, UUID, `token=`·`password:` 같은 key=value 값을 `***`로 가립니다(`digest-rs/src/mask.rs`와 같은 규칙). 줄바꿈과 백틱은 공백으로 바꿉니다. 전화번호, JWT, 긴 토큰은 Alloy가 먼저 가립니다.
- 구간: `[1m] offset 30s`. 지금부터 90초 전~30초 전의 로그를 셉니다. Loki에 몇 초 늦게 들어온 로그도 다음 평가에서 셉니다. `relativeTimeRange.from`은 90입니다. 알림은 최대 약 30초 늦게 옵니다.
- 접근 로그 제외: 5xx, 499는 `HttpAccess` ERROR로도 남지만 알리지 않습니다. 예외 로그 없이 5xx만 남는 경우는 Expo-Monitoring의 기존 규칙 `ServiceHigh5xxRate`가 맡습니다.
- 제외: `ExternalServiceUnavailableException`, `ProgramFormReservationUnavailableException`. 의존 서비스 장애로 예상되는 오류이며 form의 이전 필터도 무시했습니다.
- 묶음: `notification_settings`의 `group_by: [service, error]`. 같은 오류는 Discord 메시지 하나로 묶입니다. `group_wait` 30s, `group_interval` 1m이므로 같은 오류는 1분에 한 번까지만 옵니다(이전 Dicoshot 60초 제한과 같음). 계속 같은 상태면 `repeat_interval` 1h마다 다시 옵니다.
- `$`는 한 번만 씁니다. Grafana는 알림 규칙 provisioning에서 `$$`를 `$`로 바꾸지 않습니다.
- 서버의 알림 정책 트리는 바꾸지 않습니다. 규칙 안의 정책(simplified routing)만 씁니다.
- 해결 메시지는 보내지 않습니다(`disableResolveMessage: true`).

## 적용 순서

Expo-Monitoring의 `deploy.yml`은 main에 push될 때마다 `prometheus grafana loki alloy` 폴더를 묶어 서버에 올리고 서버의 `deploy.sh`를 실행합니다. 서버는 Docker 없이 Grafana 바이너리를 pm2로 실행합니다. 서버에 손으로 넣은 파일은 다음 배포에서 남는다고 보장할 수 없으므로, 파일은 Expo-Monitoring 저장소에 커밋합니다.

1. 서버의 Grafana pm2 프로세스 env에 `ERROR_ALERT_DISCORD_WEBHOOK_URL`을 넣습니다.
2. 값이 들어갔는지 확인합니다. 비어 있으면 Grafana가 시작하지 못하므로, 값이 나오기 전에는 다음 단계로 가지 않습니다.

   ```bash
   pm2 env <grafana-pm2-id> | grep -c '^ERROR_ALERT_DISCORD_WEBHOOK_URL: .\+'   # 1이어야 합니다
   ```

3. Loki 데이터소스의 uid를 확인합니다.

   ```bash
   curl -s -u <admin>:<password> http://<grafana-host>:3000/api/datasources | jq '.[] | {name, type, uid}'
   ```

4. `expo-errors-rules.yml`의 `datasourceUid: loki`를 실제 Loki uid로 바꿉니다.
5. 두 파일을 Expo-Monitoring 저장소의 `grafana/provisioning/alerting/`에 이 이름 그대로 추가하고 PR로 main에 머지합니다. 배포가 Grafana를 다시 시작합니다. env를 바꿨으므로 pm2가 새 env로 Grafana를 다시 띄우는지 확인합니다(`pm2 restart <grafana> --update-env`).
6. Alerting → Alert rules에서 `Expo/expo-errors/ExpoServiceError`가 Normal인지 봅니다. Contact points → `expo-discord-errors` → Test로 Discord에 메시지가 오는지 봅니다. 기존 `discord` contact point도 그대로 있는지 봅니다.
7. Explore에서 `expo-errors-rules.yml`의 `expr`를 실행해 라벨이 나오는지 봅니다. Loki 라벨이 `level`이 아니면 선택자를 바꿉니다.

## 되돌리기

provisioning 파일을 지우기만 하면 규칙이 남을 수 있습니다. Expo-Monitoring에서 두 파일의 내용을 아래로 바꿔 배포한 뒤, 다음 PR에서 파일을 지웁니다.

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
