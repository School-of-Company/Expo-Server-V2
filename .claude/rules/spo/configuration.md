---
paths:
  - "spo/src/spo/config.py"
  - "spo/.env.example"
  - "spo/compose.yaml"
---

# Configuration

- `Settings` in `config.py` (pydantic-settings) reads environment variables, and `.env` for local runs.
- Local defaults must stay self-contained: the server binds to `127.0.0.1:8085` and connects only to the Compose PostgreSQL on `127.0.0.1:35433`. Do not add defaults that point at a shared Eureka, a shared database, or any paid external API.
- `EXPO_SERVICE_URL`/`EXPO_INTERNAL_TOKEN` and `FORM_SERVICE_URL`/`FORM_INTERNAL_TOKEN` are optional pairs. With both empty the server starts and only calls to that service fail with 503; with one of them the server does not start. Tokens are `SecretStr`. `CLIENT_CONNECT_TIMEOUT` and `CLIENT_READ_TIMEOUT` are in seconds (default 3 and 10).
- `.env.example` holds local-only values. Never commit real secrets; `.env` and `.env.*` are gitignored.
