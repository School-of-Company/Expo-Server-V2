---
paths:
  - "spo/src/main/resources/application*.yaml"
  - "spo/.env.example"
  - "spo/compose.yaml"
---

# Configuration

- One `application.yaml`; environment-specific values come from environment variables. `.env` is read only for local runs (`spring.config.import: optional:file:.env[.properties]`).
- Local defaults must stay self-contained: the server binds to `127.0.0.1:8085` and connects only to the Compose PostgreSQL on `127.0.0.1:35433`. Do not add defaults that point at a shared Eureka, a shared database, or any paid external API.
- `.env.example` holds local-only values. Never commit real secrets; `.env` and `.env.*` are gitignored.
