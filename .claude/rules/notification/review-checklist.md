---
paths:
  - "notification/**"
---

# Review Checklist

Check a diff in `notification/` against this list. Report real risks first; keep style feedback minimal.

**Bugs**
- Missing `await` on async calls
- Unhandled `fetch`/`response.json()` rejection leaking as a 500
- Missing exception handling
- Incorrect HTTP status codes (check `.claude/rules/notification/architecture.md`'s Error Contract)

**Security (notification-server-specific)**
- Request input reaching a provider, URL, or path without validation
- Push tokens, credentials, or full notification payloads logged or leaked into a client-facing error
- Hardcoded secrets
- `process.env` read outside a provider / validated `ConfigService`

**Missing tests**
- New endpoint without tests
- Failure cases not tested (400, upstream failure)

**Performance**
- Blocking I/O inside async context
- Sequential upstream calls in a loop that could be batched
