---
paths:
  - "spo/**"
---

# Workflow

## Run and check

- Local run: `cp .env.example .env`, `docker compose up -d --wait`, then `./gradlew bootRun`. Health: `curl http://127.0.0.1:8085/actuator/health`.
- `bootRun` needs a valid `JWT_PUBLIC_KEY` in `.env`; tests inject their own key (`TestJwt`).
- Tests need the Compose PostgreSQL to be running (CI starts the same Compose file). Expo and Form are replaced by the local `StubProvider` HTTP server; `TestProbeController` exists only so tests can exercise security and error handling over HTTP. Focused test: `./gradlew test --tests 'fully.qualified.TestClass'`.
- Before a code PR, run the CI command: `./gradlew build ktlintCheck spotlessCheck --no-daemon`. Fix formatting with `./gradlew spotlessApply`.
- When changing an endpoint, configuration default, or migration, update or add a test that covers the changed behavior.

## Git and PRs

- `.omo/` is local-only working material and is gitignored. Do not copy its contents into the README, commits, PR bodies, or code comments.
- Obtain user approval before committing, pushing, creating a PR, or merging.
- Commits use `type(scope): Korean description`; PR titles use `[scope] Korean description`. See `.claude/shared/commit-conventions.md`.
- Do not change other repositories (Gateway, Config, Expo, Form) as part of work here unless the user asks.

Task-specific workflows live in `.agents/skills/` and `.claude/skills/`. Use the relevant skill and verify its examples against current source.
