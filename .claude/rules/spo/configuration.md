---
paths:
  - "spo/src/spo/config.py"
  - "spo/.env.example"
  - "spo/compose.yaml"
---

# Configuration

- `Settings` in `config.py` (pydantic-settings) reads environment variables, and `.env` for local runs.
- Local defaults must stay self-contained: the server binds to `127.0.0.1:8085` and connects only to the Compose PostgreSQL on `127.0.0.1:35433`. Do not add defaults that point at a shared Eureka, a shared database, or any paid external API.
- `.env.example` holds local-only values. Never commit real secrets; `.env` and `.env.*` are gitignored.
