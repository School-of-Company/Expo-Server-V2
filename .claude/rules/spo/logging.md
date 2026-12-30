---
paths:
  - "spo/src/**"
  - "spo/tests/**"
---

# Logging

- Every stdout line is one JSON object (`JsonFormatter` in `logging.py`) with `@timestamp`, `level`, `service`, `module`, and `message`. uvicorn logs go through the same formatter. This is the format shared by all Expo services, so fix the service output rather than adding parser fallbacks.
- `level` uses the Expo values (`WARNING` is written as `WARN`, `CRITICAL` as `ERROR`). `stack_trace` starts with `<ExceptionName>: <message>` so the error alert can group by exception.
- `module` comes from the logger name (`spo.<feature>` gives `<feature>`), so log with `logging.getLogger(__name__)`.
- Unhandled exceptions are logged once by uvicorn; do not log them again in an exception handler.
- Logs go to stdout only. The old `local`-profile file copy (`~/.expo/logs/...`) was not carried over.
