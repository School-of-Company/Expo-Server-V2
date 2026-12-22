# tempo

운영 서버에 Grafana Tempo를 설치하고 Alloy·Grafana에 연결하는 파일입니다(#50). Tempo는 요청 한 건이 서비스를 지나며 쓴 구간별 시간(trace)을 저장합니다. CI와 배포 워크플로는 이 폴더를 쓰지 않습니다. 운영자가 서버에 손으로 적용합니다.

흐름: 서비스 → Alloy(OTLP/HTTP 4318, `/v1/traces`) → Tempo(OTLP/gRPC 4317) ← Grafana(3200)

## 파일

| 파일 | 내용 | 적용 위치 |
| --- | --- | --- |
| `tempo.yml` | Tempo 2.10 설정. single binary, 로컬 디스크 저장, OTLP gRPC 4317·HTTP 4318 수신, 보관 30일(`block_retention: 720h`) | Tempo 컨테이너 |
| `docker-compose.tempo.yml` | Tempo 컨테이너. Expo-Monitoring 네트워크에 붙고 호스트 포트를 열지 않습니다 | 서버 |
| `alloy-traces.alloy` | `otelcol.receiver.otlp` → `otelcol.processor.batch` → `otelcol.exporter.otlp`(Tempo) | 기존 Alloy 설정 끝 |
| `grafana/datasource-tempo.yml` | Tempo 데이터소스. span에서 같은 traceId의 Loki 로그로 이동합니다 | Grafana `provisioning/datasources/` |
| `grafana/loki-derived-fields.yml` | Loki 로그의 `traceId` 키에서 Tempo trace로 이동하는 derived field 조각 | 기존 Loki 데이터소스의 `jsonData` |
| `grafana/dashboard-trace.json` | traceId로 묶은 서비스 간 로그 패널, Kafka 이벤트 발행 수 패널 | Grafana 대시보드 가져오기 |

## 적용 전 확인

### 디스크 (샘플링 100%, 30일 보관)

1. 하루 요청 수를 Prometheus에서 봅니다. Gateway 요청은 `gateway_http_requests_total`로 따로 셉니다.

   ```promql
   sum(increase(http_server_requests_seconds_count[1d]))
   ```

2. 요청 한 건은 서버 span 하나와 내부 span 여러 개(다른 서비스 호출, Spring Security 등)를 만듭니다. 처음에는 요청당 span 10개로 잡습니다.
3. 필요한 디스크 = 하루 요청 수 × 10 × 1KB × 30일 × 1.2. 1KB는 압축 전 span 크기로 잡은 보수적인 값입니다. 1.2는 WAL과 compaction 여유입니다.
   예: 하루 10만 건 × 10 × 1KB = 하루 1GB, 30일이면 약 36GB.
4. `df -h /var/lib/docker`로 Docker 볼륨 디스크에 그만큼 여유가 있는지 봅니다. Loki·Prometheus도 같은 디스크를 쓰는지 함께 봅니다.
5. 적용하고 하루가 지나면 실제 사용량에 30을 곱해 다시 확인합니다. 모자라면 서비스의 `TRACING_SAMPLING_PROBABILITY`를 낮추거나 `block_retention`을 줄입니다.

   ```bash
   docker system df -v | grep tempo-data
   ```

### 메모리

- Tempo는 최근 trace를 메모리에 두고, compaction 때 사용량이 잠깐 늘어납니다. `free -h`로 1GB 이상 여유가 있는지 봅니다.
- 적용 뒤 며칠 동안 사용량을 봅니다: `docker stats $(docker compose -f docker-compose.tempo.yml ps -q tempo)`.

### 네트워크·라벨

- `docker network ls`에 `expo-monitoring_monitoring`이 있는지 봅니다. 이름이 다르면 이 폴더의 `.env`에 `MONITORING_NETWORK`를 둡니다.
- `docker network inspect expo-monitoring_monitoring`으로 Alloy와 Grafana가 이 네트워크에 있는지 봅니다. Alloy가 컨테이너가 아니면 Tempo의 4317을 다른 호스트 포트(예: `127.0.0.1:14317:4317`)로 publish하고, `alloy-traces.alloy`의 `tempo:4317`을 그 주소로 바꿉니다. Alloy가 4317을 쓰므로 같은 호스트 포트는 쓸 수 없습니다.
- Grafana Explore에서 Loki에 `{level=~".+"}`를 실행해 로그가 나오는지 봅니다. 데이터소스와 대시보드의 Loki 쿼리는 `level` 스트림 라벨을 씁니다(digest 기본 쿼리 `{level="ERROR"}`와 같은 라벨). 라벨이 다르면 `datasource-tempo.yml`의 `query`와 대시보드 패널 1의 선택자를 바꿉니다.

## 적용 순서

1. 이 폴더를 서버의 별도 폴더로 복사합니다. compose 프로젝트 이름과 볼륨 이름(`<폴더 이름>_tempo-data`)이 폴더 이름을 따르므로, Expo-Monitoring 폴더 안에 섞지 않습니다.
2. Tempo를 띄웁니다. 시작하고 15초쯤은 `not ready`가 나올 수 있습니다. `ready`가 나오면 됩니다.

   ```bash
   cd tempo
   docker compose -f docker-compose.tempo.yml up -d tempo
   docker run --rm --network expo-monitoring_monitoring busybox:1.37 wget -qO- http://tempo:3200/ready
   ```

3. Alloy에 수신기를 붙입니다.
   - `alloy-traces.alloy`의 내용을 기존 Alloy 설정 끝에 붙입니다. 같은 이름의 component(`otelcol.receiver.otlp "traces"` 등)가 이미 있으면 이름을 바꿉니다.
   - Alloy 컨테이너에 4317·4318을 publish합니다. 서비스가 닿는 주소에만 열고 인터넷에는 열지 않습니다. 열린 포트로는 누구나 span을 보낼 수 있습니다.
   - 포트를 새로 publish하므로 Alloy 컨테이너를 다시 만듭니다. Alloy UI(기본 12345)에서 세 component가 healthy인지 봅니다.
4. Grafana를 연결합니다.
   - Loki 데이터소스의 uid를 확인합니다.

     ```bash
     curl -s -u <admin>:<password> http://<grafana-host>:3000/api/datasources | jq '.[] | {name, type, uid}'
     ```

   - `grafana/datasource-tempo.yml`의 `datasourceUid: loki`를 실제 Loki uid로 바꾸고 Grafana의 `provisioning/datasources/`에 복사합니다.
   - Loki 데이터소스를 provisioning 파일로 만들었으면 `grafana/loki-derived-fields.yml`의 `derivedFields`를 그 파일의 Loki `jsonData` 아래에 합칩니다. 이 조각만 담은 Loki 항목을 새로 만들면 Loki 데이터소스의 url이 사라집니다.
   - Loki 데이터소스를 UI로 만들었으면 Connections → Data sources → Loki → Derived fields에 같은 값을 넣습니다. Name `traceId`, Regex `"traceId":\s*"(\w+)"`, Internal link는 Tempo, Query는 `${__value.raw}`입니다.
   - Grafana를 재시작합니다. Tempo 데이터소스에서 Save & test가 성공하는지 봅니다.
5. Dashboards → New → Import에서 `grafana/dashboard-trace.json`을 가져옵니다. 대시보드 상단에서 Loki·Prometheus 데이터소스를 고릅니다.
   - 패널 1은 traceId 칸에 값을 넣으면 그 요청이 지나간 모든 서비스의 로그를 시간순으로 보여 줍니다. 로그의 traceId 링크를 누르면 Tempo trace가 열립니다.
   - 패널 2는 대시보드 기간 동안의 Kafka 이벤트 발행 수를 서비스·토픽·결과별로 보여 줍니다.
6. 서비스를 연결합니다(아래 규약). 한 서비스부터 켭니다. Explore → Tempo에서 `{resource.service.name="<Eureka 앱 이름>"}`으로 trace가 나오는지 봅니다.

## 서비스 연결 규약

모든 서비스가 같은 이름과 의미를 씁니다.

| 항목 | 값 |
| --- | --- |
| `OTLP_TRACING_ENDPOINT` | Alloy OTLP/HTTP의 전체 URL. 예: `http://<alloy-host>:4318/v1/traces`. 비어 있으면 span을 내보내지 않습니다. `traceparent` 전파와 로그의 `traceId`는 그대로 동작합니다. |
| `TRACING_SAMPLING_PROBABILITY` | 0.0~1.0. 기본값 1.0(전부 보냄). |
| `service.name` | Eureka 앱 이름(`spring.application.name`, Nest는 Eureka에 등록하는 앱 이름). 로그의 `service` 키와 같은 값입니다. |

- Kafka 이벤트 발행 수는 trace가 아니라 Prometheus 카운터 `kafka_events_published_total`에서 셉니다. 태그는 `topic`과 `result`(`success`|`failure`)입니다. trace는 요청 한 건의 구간별 시간을 보여 줍니다.
- 서비스 이름 라벨은 `application`이 아니라 `service`입니다. Prometheus가 Eureka로 수집 대상을 찾을 때 이 라벨을 붙입니다. digest 쿼리(`sum by (service)`, `up{job="eureka-services"}`)가 같은 라벨을 씁니다. Kotlin 서비스는 `management.metrics.tags.application`을 두지 않으므로 `application` 라벨이 없습니다. 카운터에 `service`나 `application` 태그를 직접 달지 않습니다. 직접 단 `service` 태그는 수집 라벨과 충돌합니다.
- Kafka 메시지 헤더 전파는 범위 밖입니다. consumer 쪽 처리는 발행한 요청의 trace와 이어지지 않습니다.

## 되돌리기

적용의 반대 순서로 합니다.

1. 서비스: `OTLP_TRACING_ENDPOINT`를 비우고 재시작합니다. span 전송만 멈춥니다.
2. Alloy: 붙인 세 component와 4317·4318 publish를 지우고 Alloy 컨테이너를 다시 만듭니다.
3. Grafana: 대시보드와 Loki derived field를 지웁니다. provisioning 파일을 지우기만 하면 Tempo 데이터소스가 남습니다. `datasource-tempo.yml`의 내용을 아래로 바꾸고 Grafana를 재시작한 뒤 파일을 지웁니다.

   ```yaml
   apiVersion: 1
   deleteDatasources:
     - name: Tempo
       orgId: 1
   ```

4. Tempo: `docker compose -f docker-compose.tempo.yml down`. 볼륨(trace 데이터)은 남습니다. `down -v`는 trace 데이터를 지우며 되살릴 수 없습니다.

## 버전

이미지는 `grafana/tempo:2.10.11`로 고정합니다. Tempo 3.x는 쓰기 경로와 설정 키가 다릅니다. 올릴 때는 `tempo-cli migrate config`로 `tempo.yml`을 먼저 옮깁니다.
