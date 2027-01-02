---
paths:
  - "spo/src/**"
  - "spo/tests/**"
  - "spo/pyproject.toml"
  - "spo/alembic.ini"
  - "spo/migrations/**"
---

# Architecture

Python 3.13 service on FastAPI, managed with uv. PostgreSQL (SQLAlchemy 2 async on asyncpg) stores application data. Only the shared foundation exists (error format, JSON logging, health, admin JWT check, access log); there is no domain code yet.

- Layout follows fastapi-best-practices: shared code in `src/spo/` (`main.py`, `config.py`, `exceptions.py`, `logging.py`), one package per feature in `src/spo/<feature>/` with `router.py`, `schemas.py`, `service.py`, `models.py`, `dependencies.py` as needed. Tests mirror it under `tests/<feature>/`.
- Keep `service.py` free of FastAPI imports so `evals/` can call it directly.
- Do not create empty placeholder files. Add a dependency only when the code that needs it lands in the same change.
- `main.py` creates one `AsyncEngine` in the lifespan and keeps it in `app.state.db`. The server does not connect to the database at startup.

## Migrations

- Alembic owns the schema. Revisions are in `migrations/versions/`; name them with the next number (`0002_<slug>.py`).
- Everything lives in the `spo` schema, including the history table `spo.alembic_version`. `migrations/env.py` creates the schema because the history table is created before the first revision runs. Write `schema="spo"` explicitly in every revision.
- In `env.py`, do not run SQL on the connection before `context.begin_transaction()`. Alembic would then not commit, and the migration would be rolled back without an error.
- Migrations are a separate command. The server does not run them at startup, and readiness does not check the revision.

## Contracts to preserve

- Errors use the `{status, message}` body from `exceptions.py` with the Korean messages of the old Spring handler (400 `잘못된 요청입니다.`, other framework errors `요청을 처리할 수 없습니다.`, 500 `서버 오류가 발생했습니다.`). A custom `HTTPException` detail is returned as the message; its headers are kept.
- Health stays at `/actuator/health`, `/actuator/health/{liveness,readiness}` and `/actuator/prometheus`. Readiness checks only the database.
- `AdminAuthMiddleware` (`auth/`) validates RS256 bearer JWTs with `JWT_PUBLIC_KEY` and denies by default: GET `/actuator/health`, `/actuator/health/*` and `/actuator/prometheus` are open, `/spo` and `/spo/*` require `ROLE_ADMIN`, everything else is 403 and WebSocket connections are closed. The token needs a positive numeric `sub` (the admin ID, in `request.state.admin_id`), a non-blank string `role`, valid `iat`/`exp`, and a lifetime of at most 15 minutes. Do not trust identity headers such as `X-User-Id`.
