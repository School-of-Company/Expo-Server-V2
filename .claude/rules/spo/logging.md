---
paths:
  - "spo/src/main/kotlin/**"
  - "spo/src/test/kotlin/**"
  - "spo/src/main/resources/logback-spring.xml"
  - "spo/src/main/resources/application*.yaml"
---

# Logging

- Every stdout line is one JSON object (`logback-spring.xml`, `LogstashEncoder`) with `@timestamp`, `level`, `service`, `module`, and `message`. Nothing else goes to stdout; the Spring banner is off. This is the format shared by all Expo services, so fix the service output rather than adding parser fallbacks.
- `module` comes from the logger name through `ModuleNameConverter`, never from the call site.
- Only under the `local` Spring profile, the same JSON is also written to `${EXPO_LOG_DIR:-~/.expo/logs}/expo-spo-server/app.log` for the local log collector. Without that profile nothing is written to disk.
- `HttpAccessLogFilter` writes one line per request (`<METHOD> <path> status: <code> (<ms>ms)`, module `HttpAccess`). Query strings, headers, cookies, and bodies are never logged. `/actuator/**` is skipped. Disable with `LOGGING_HTTP_ACCESS_ENABLED=false`.
