---
paths:
  - "notification/src/logging/**"
  - "notification/src/kafka/**"
  - "notification/src/main.ts"
---

# Logging

The Expo log standard, shared by every service (Spring and Nest) so the shared Loki in Expo-Monitoring labels them the same way:

- Every line on stdout is one JSON object with at least `@timestamp` (ISO-8601), `level` (uppercase
  `TRACE`/`DEBUG`/`INFO`/`WARN`/`ERROR`; Nest `fatal` is written as `ERROR`, `verbose` as `TRACE`),
  `service` (`expo-notification-server`, the Eureka app name), `module` and `message`. Errors add
  `stack_trace`. Nothing else goes to stdout — never `console.log` in the service (the `ops/` CLI is not
  the service).
- The log pipeline reads only these key names and has no per-service fallback. If this server's logs
  are missing or mis-labelled, fix the log output here, never add parsing fallbacks to the pipeline.
- `src/logging/json-logger.ts` (`JsonLogger`, pino) is installed with `Logger.overrideLogger()` at the
  top of `main.ts`, so config loading and fail-fast exits are JSON too. `module` is the Nest logger
  context (`new Logger(Foo.name)`), the same mapping as nestjs-pino's `renameContext: 'module'`; lines
  without a context get `app`. Never pass `module` at the call site. kafkajs logs go through
  `kafkaLogCreator` with `module` `kafkajs`.
- `LOG_LEVEL` (default `info`). Only when `CONFIG_PROFILE` (else `NODE_ENV`) is explicitly `local` is
  stdout also mirrored to `${EXPO_LOG_DIR:-~/.expo/logs}/expo-notification-server/app.log` for the local
  Loki file tail. Unlike the config fetch, an unset profile is not local. Elsewhere stdout only (pm2
  captures it); add no log file settings there.
- Trace: `traceContextMiddleware` (`src/tracing/`, registered first in `main.ts`) joins a valid incoming
  `traceparent` (and its `tracestate`) or starts a new trace and sets `X-Trace-Id` on the response. Every
  line written while handling the HTTP request, the access log included, adds `traceId`.
  `postInternal`/`getInternal` send `traceparent` and `tracestate` only inside a request. Kafka consumers
  and schedulers have no trace. `W3CTraceContextPropagator` from `@opentelemetry/core` parses and writes
  both headers.
- Span export: when `OTLP_TRACING_ENDPOINT` holds an http(s) URL ending in `/v1/traces`, the OTel SDK starts before the app loads
  and exports request spans over OTLP to Alloy, which forwards them to Tempo. Empty or unset means no export, so the variable
  is optional. `TRACING_SAMPLING_PROBABILITY` (default `1.0`) sets a parent-based ratio sampler. The logged `traceId` must equal
  the exported trace id. `/metrics` and `/health` make no spans. Server setup: `monitoring/tempo/README.md`.
- Kafka publish count: wrap each produce in `MetricsProvider.countPublish(topic, fn)` so `kafka_events_published_total`
  records `topic` and `result` (`success` or `failure`). Add no `service` label; the Eureka scrape adds it. DLQ produces are counted too.
