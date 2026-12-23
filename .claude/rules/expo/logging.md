---
paths:
  - "expo/src/main/kotlin/team/startup/expo/global/logging/**"
  - "expo/src/main/resources/logback*.xml"
  - "expo/src/main/resources/application*.yaml"
---

# Logging

The Expo log standard, shared by every Expo service (Spring and Nest alike) so the shared Loki in Expo-Monitoring can label them the same way:

- Every line written to stdout is one JSON object (`logback-spring.xml`, `LogstashEncoder`) with at least `@timestamp` (ISO-8601/RFC3339), `level` (uppercase `TRACE`/`DEBUG`/`INFO`/`WARN`/`ERROR`), `service` (the Eureka app name, `spring.application.name`), `module` and `message`. Other keys (MDC values, `logger_name`, `stack_trace`) may follow. Nothing else goes to stdout: the Spring banner is off and Logback status warnings must not appear.
- The log pipeline reads only these key names and has no per-service fallback. When a service's logs do not show up or the fields do not match, fix the service's log output, never add parsing fallbacks to the pipeline.
- Tracing: Micrometer Tracing with the OpenTelemetry bridge (`spring-boot-micrometer-tracing-opentelemetry`) continues an incoming W3C `traceparent` or starts a new trace, and puts `traceId`/`spanId` into MDC, so log lines inside a request carry them. Feign calls forward `traceparent` (`feign-micrometer`). `traceId` is the cross-service key for Loki queries, the same key the Nest services write; do not rename it or add a custom trace header or filter. Work handed to another thread pool loses the trace unless the executor is wrapped (`ContextExecutorService.wrap`).
- Span export: `OtlpTracingConfig` sends spans over OTLP (`opentelemetry-exporter-otlp`) to Alloy, which forwards them to Tempo, only when `OTLP_TRACING_ENDPOINT` is set (full URL ending in `/v1/traces`). Empty or unset means no exporter, so the variable is optional. Do not use the Boot property `management.opentelemetry.tracing.export.otlp.endpoint`: an empty value fails startup. `TRACING_SAMPLING_PROBABILITY` sets `management.tracing.sampling.probability` (default `1.0`). Setup on the server: `monitoring/tempo/README.md`.
- Kafka publish count: send through `KafkaPublishMetrics.record(topic) { ... }` so the `kafka.events.published` counter records `topic` and `result` (`success` or `failure`). Do not add a `service` tag; the Eureka scrape adds it. Dead-letter (`.dlt`) sends are counted too, under the actual `.dlt` topic name.
- `module` is derived from the logger name by `ModuleNameConverter`, never set at the call site: for `team.startup.expo.{domain|global}.<x>...` it is `<x>`, otherwise the logger name's parent package. Nest services reuse the per-class logger context (`nestjs-pino` `renameContext: 'module'`).
- `HttpAccessLogFilter` writes one access log line per request after the chain completes, before Spring Security so 401/403 are included: `<METHOD> <path> status: <code> (<ms>ms)` with module `HttpAccess` (logger name `HttpAccess`). The path is the matched route template, else the raw URI without query string (max 200 chars); query strings, headers, cookies and bodies are never logged. Level is INFO below 400, WARN for 4xx, ERROR for 5xx and for a client abort (logged as 499). `/actuator/**` and Swagger/API-docs paths are skipped. Disable with `LOGGING_HTTP_ACCESS_ENABLED=false` (`logging.http-access.enabled`, default true).
- With the `local` profile the same JSON is also written to `${EXPO_LOG_DIR:-~/.expo/logs}/<service>/app.log` for the local Loki file tail. Production writes stdout only (pm2 captures it); add no log file settings there.
