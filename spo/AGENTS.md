# Expo Spo Server

Single-module service built with Kotlin 2.3.21, Spring Boot 4.1.1, Java 21, and Gradle 9.7.1 (same versions as Expo-Report-Server). PostgreSQL with Flyway stores application data. The repository is at the bootstrap stage: there is an application entry point, Actuator health, and one Flyway migration, and no domain code yet.

## Where to work

- Kotlin source: `src/main/kotlin/team/startup/spo`. The Spring application ID is `expo-spo-server`.
- When domain code arrives, follow the layout of the sibling Expo services: feature packages under `domain/<feature>` (`presentation`, `service`, `service/impl`, `repository`, `entity`) and shared code under `global`.
- One API, one service: each endpoint gets its own service interface and exactly one `*ServiceImpl` with `execute(...)`.
- Use constructor injection. On request DTO properties, use explicit `@field:` targets for Jakarta validation.
- Outgoing HTTP: use Spring `RestClient`; for fixed internal APIs of other Expo services, use `@HttpExchange` interfaces backed by `RestClient`. Do not add OpenFeign.
- Add a dependency only when the code that needs it lands in the same change. Security, JPA, Eureka, and HTTP client starters are not on the classpath yet.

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
- Tests need the Compose PostgreSQL to be running (CI starts the same Compose file). Focused test: `./gradlew test --tests 'fully.qualified.TestClass'`.
- Before a code PR, run the CI command: `./gradlew build ktlintCheck spotlessCheck --no-daemon`. Fix formatting with `./gradlew spotlessApply`.
- When changing an endpoint, configuration default, or migration, update or add a test that covers the changed behavior.

## Git and PRs

- `.omo/` is local-only working material and is gitignored. Do not copy its contents into the README, commits, PR bodies, or code comments.
- Obtain user approval before committing, pushing, creating a PR, or merging.
- Commits use `type(scope): Korean description`; PR titles use `[scope] Korean description`. See `.claude/shared/commit-conventions.md`.
- Do not change other repositories (Gateway, Config, Expo, Form) as part of work here unless the user asks.

Task-specific workflows live in `.agents/skills/` and `.claude/skills/`. Use the relevant skill and verify its examples against current source.
