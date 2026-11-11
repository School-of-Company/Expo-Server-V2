# Expo Spo Server

Single-module service built with Kotlin 2.3.21, Spring Boot 4.1.1, Java 21, and Gradle 9.7.1 (same versions as Expo-Report-Server). PostgreSQL with Flyway stores application data. The shared foundation is in place (error format, JSON logging, admin JWT security, internal API clients); there is no domain code yet.

## Where to work

- Kotlin source: `src/main/kotlin/team/startup/spo`. The Spring application ID is `expo-spo-server`. Shared code lives in `global/{exception,logging,security,client}`.
- When domain code arrives, follow the layout of the sibling Expo services: feature packages under `domain/<feature>` (`presentation`, `service`, `service/impl`, `repository`, `entity`).
- One API, one service: each endpoint gets its own service interface and exactly one `*ServiceImpl` with `execute(...)`.
- Use constructor injection. On request DTO properties, use explicit `@field:` targets for Jakarta validation.
- Add a dependency only when the code that needs it lands in the same change. JPA and Eureka are not on the classpath yet.

## Contracts to preserve

- Errors use `ExpectedException(HttpStatus, message)` and the `{status, message}` body from `GlobalExceptionHandler`. Do not add exception subclasses per error.
- `SecurityConfig` validates RS256 bearer JWTs with `JWT_PUBLIC_KEY`; `/spo/**` requires `ROLE_ADMIN`, `/actuator/health` and `/actuator/prometheus` are open, everything else is denied. The token needs a positive numeric `sub` (the admin ID), a non-blank string `role`, valid `iat`/`exp`, and an issued lifetime no longer than 15 minutes. Do not trust identity headers such as `X-User-Id`.
- Outgoing HTTP uses Spring `RestClient`; fixed internal APIs of other Expo services are `@HttpExchange` interfaces (`ExpoApi`, `FormApi`) built in `ClientsConfig`. Do not add OpenFeign. Each call sends only the receiver's `X-Internal-Token`. A blank URL and token pair keeps startup working and answers 503 on that provider's calls; setting only one of the pair fails startup.
- A provider error status or a connection/timeout failure throws `ProviderException` (`status` is null when no response arrived); unhandled, it becomes 502. Handle the statuses that mean something to the caller (for example 404) where the call is made. Never put a provider's response body in logs or responses.
- No retries or circuit breakers yet; only connect and read timeouts. Do not retry calls that are not idempotent.

## Logging

- Every stdout line is one JSON object (`logback-spring.xml`, `LogstashEncoder`) with `@timestamp`, `level`, `service`, `module`, and `message`. Nothing else goes to stdout; the Spring banner is off. This is the format shared by all Expo services, so fix the service output rather than adding parser fallbacks.
- `module` comes from the logger name through `ModuleNameConverter`, never from the call site.
- Only under the `local` Spring profile, the same JSON is also written to `${EXPO_LOG_DIR:-~/.expo/logs}/expo-spo-server/app.log` for the local log collector. Without that profile nothing is written to disk.
- `HttpAccessLogFilter` writes one line per request (`<METHOD> <path> status: <code> (<ms>ms)`, module `HttpAccess`). Query strings, headers, cookies, and bodies are never logged. `/actuator/**` is skipped. Disable with `LOGGING_HTTP_ACCESS_ENABLED=false`.

## Configuration

- One `application.yaml`; environment-specific values come from environment variables. `.env` is read only for local runs (`spring.config.import: optional:file:.env[.properties]`).
- Local defaults must stay self-contained: the server binds to `127.0.0.1:8085` and connects only to the Compose PostgreSQL on `127.0.0.1:35433`. Do not add defaults that point at a shared Eureka, a shared database, or any paid external API.
- `.env.example` holds local-only values. Never commit real secrets; `.env` and `.env.*` are gitignored.

## Database

- Flyway owns the dedicated `spo` schema (`spring.flyway.default-schema: spo`), including `spo.flyway_schema_history`. It creates the schema when it is missing.
- Put schema changes in new versioned scripts under `src/main/resources/db/migration`. Never edit a migration that has been merged.
- Do not read or write another service's database; use that service's API.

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
