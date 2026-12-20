---
paths:
  - "spo/src/main/kotlin/**"
  - "spo/src/test/kotlin/**"
  - "spo/build.gradle.kts"
  - "spo/settings.gradle.kts"
  - "spo/gradle/**"
---

# Architecture

Single-module service built with Kotlin 2.3.21, Spring Boot 4.1.1, Java 21, and Gradle 9.7.1 (same versions as Expo-Report-Server). PostgreSQL with Flyway stores application data. The shared foundation is in place (error format, JSON logging, admin JWT security, internal API clients); there is no domain code yet.

- Kotlin source: `src/main/kotlin/team/startup/spo`. The Spring application ID is `expo-spo-server`. Shared code lives in `global/{exception,logging,security,client}`.
- When domain code arrives, follow the layout of the sibling Expo services: feature packages under `domain/<feature>` (`presentation`, `service`, `service/impl`, `repository`, `entity`).
- One API, one service: each endpoint gets its own service interface and exactly one `*ServiceImpl` with `execute(...)`.
- Add a dependency only when the code that needs it lands in the same change. JPA and Eureka are not on the classpath yet.

## Contracts to preserve

- Errors use `ExpectedException(HttpStatus, message)` and the `{status, message}` body from `GlobalExceptionHandler`. Do not add exception subclasses per error.
- `SecurityConfig` validates RS256 bearer JWTs with `JWT_PUBLIC_KEY`; `/spo/**` requires `ROLE_ADMIN`, `/actuator/health` and `/actuator/prometheus` are open, everything else is denied. The token needs a positive numeric `sub` (the admin ID), a non-blank string `role`, valid `iat`/`exp`, and an issued lifetime no longer than 15 minutes. Do not trust identity headers such as `X-User-Id`.
- Outgoing HTTP uses Spring `RestClient`; fixed internal APIs of other Expo services are `@HttpExchange` interfaces (`ExpoApi`, `FormApi`) built in `ClientsConfig`. Do not add OpenFeign. Each call sends only the receiver's `X-Internal-Token`. A blank URL and token pair keeps startup working and answers 503 on that provider's calls; setting only one of the pair fails startup.
- A provider error status or a connection/timeout failure throws `ProviderException` (`status` is null when no response arrived); unhandled, it becomes 502. Handle the statuses that mean something to the caller (for example 404) where the call is made. Never put a provider's response body in logs or responses.
- No retries or circuit breakers yet; only connect and read timeouts. Do not retry calls that are not idempotent.
