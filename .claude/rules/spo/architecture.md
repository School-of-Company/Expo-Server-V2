---
paths:
  - "spo/src/**"
  - "spo/tests/**"
  - "spo/pyproject.toml"
---

# Architecture

Python 3.13 service on FastAPI, managed with uv. PostgreSQL (asyncpg) stores application data. Only the shared foundation exists (error format, JSON logging, health); there is no domain code yet.

- Layout follows fastapi-best-practices: shared code in `src/spo/` (`main.py`, `config.py`, `exceptions.py`, `logging.py`), one package per feature in `src/spo/<feature>/` with `router.py`, `schemas.py`, `service.py`, `models.py`, `dependencies.py` as needed. Tests mirror it under `tests/<feature>/`.
- Keep `service.py` free of FastAPI imports so `evals/` can call it directly.
- Do not create empty placeholder files. Add a dependency only when the code that needs it lands in the same change.

## Contracts to preserve

- Errors use the `{status, message}` body from `exceptions.py` with the Korean messages of the old Spring handler (400 `잘못된 요청입니다.`, other framework errors `요청을 처리할 수 없습니다.`, 500 `서버 오류가 발생했습니다.`). A custom `HTTPException` detail is returned as the message; its headers are kept.
- Health stays at `/actuator/health`, `/actuator/health/{liveness,readiness}` and `/actuator/prometheus`. Readiness checks only the database.
