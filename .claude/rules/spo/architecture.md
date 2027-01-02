---
paths:
  - "spo/src/**"
  - "spo/tests/**"
  - "spo/pyproject.toml"
---

# Architecture

Python 3.13 service on FastAPI, managed with uv. PostgreSQL (asyncpg) stores application data. Only the shared foundation exists (error format, JSON logging, health, admin JWT check, access log, Expo and Form internal API clients); there is no domain code yet.

- Layout follows fastapi-best-practices: shared code in `src/spo/` (`main.py`, `config.py`, `exceptions.py`, `logging.py`), one package per feature in `src/spo/<feature>/` with `router.py`, `schemas.py`, `service.py`, `models.py`, `dependencies.py` as needed. Tests mirror it under `tests/<feature>/`.
- Keep `service.py` free of FastAPI imports so `evals/` can call it directly.
- `clients/` calls other Expo services (`ExpoApi`, `FormApi`, shared code in `base.py`) and is also free of FastAPI imports. The app keeps one instance of each in `app.state.expo_api` and `app.state.form_api`.
- Do not create empty placeholder files. Add a dependency only when the code that needs it lands in the same change.

## Contracts to preserve

- Errors use the `{status, message}` body from `exceptions.py` with the Korean messages of the old Spring handler (400 `잘못된 요청입니다.`, other framework errors `요청을 처리할 수 없습니다.`, 500 `서버 오류가 발생했습니다.`). A custom `HTTPException` detail is returned as the message; its headers are kept.
- An unhandled `ProviderNotConfigured` answers 503 (`<name> 서비스 연결이 설정되지 않았습니다.`). An unhandled `ProviderError` (error status, no response, unreadable body) answers 502 `연동 서비스 호출에 실패했습니다.`. Never put the upstream body in the response or the log.
- Health stays at `/actuator/health`, `/actuator/health/{liveness,readiness}` and `/actuator/prometheus`. Readiness checks only the database.
- `AdminAuthMiddleware` (`auth/`) validates RS256 bearer JWTs with `JWT_PUBLIC_KEY` and denies by default: GET `/actuator/health`, `/actuator/health/*` and `/actuator/prometheus` are open, `/spo` and `/spo/*` require `ROLE_ADMIN`, everything else is 403 and WebSocket connections are closed. The token needs a positive numeric `sub` (the admin ID, in `request.state.admin_id`), a non-blank string `role`, valid `iat`/`exp`, and a lifetime of at most 15 minutes. Do not trust identity headers such as `X-User-Id`.
