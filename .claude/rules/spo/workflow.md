---
paths:
  - "spo/**"
---

# Workflow

## Run and check

- Local run: `cp .env.example .env`, `docker compose up -d --wait`, `uv run alembic upgrade head`, then `uv run python -m spo`. Health: `curl http://127.0.0.1:8085/actuator/health`.
- Running the server needs a valid `JWT_PUBLIC_KEY` in `.env`; tests make their own key pair (`tests/support.py`).
- New migration: `uv run alembic revision --rev-id <next number> -m "<slug>"`. In the image: `docker run --rm --entrypoint alembic <env> <image> upgrade head`. It needs only the `POSTGRES_*` variables.
- Tests need the Compose PostgreSQL to be running (CI starts the same Compose file). Focused test: `uv run pytest tests/<path>::<test>`.
- Before a code PR, run what CI runs: `uv run ruff check`, `uv run ruff format --check`, `uv run pytest`. Fix formatting with `uv run ruff format`.
- When changing an endpoint, configuration default, or migration, update or add a test that covers the changed behavior.

## Git and PRs

- `.omo/` is local-only working material and is gitignored. Do not copy its contents into the README, commits, PR bodies, or code comments.
- Obtain user approval before committing, pushing, creating a PR, or merging.
- Commits use `type(scope): Korean description`; PR titles use `[scope] Korean description`. See `.claude/shared/commit-conventions.md`.
- Do not change other repositories (Gateway, Config, Expo, Form) as part of work here unless the user asks.

Task-specific workflows live in `.agents/skills/` and `.claude/skills/`. Use the relevant skill and verify its examples against current source.
