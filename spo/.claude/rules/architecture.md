---
paths:
  - "src/main/kotlin/**"
  - "src/test/kotlin/**"
  - "build.gradle.kts"
  - "settings.gradle.kts"
  - "gradle/**"
---

# Architecture

Single-module service built with Kotlin 2.3.21, Spring Boot 4.1.1, Java 21, and Gradle 9.7.1 (same versions as Expo-Report-Server). PostgreSQL with Flyway stores application data. The repository is at the bootstrap stage: there is an application entry point, Actuator health, and one Flyway migration, and no domain code yet.

- Kotlin source: `src/main/kotlin/team/startup/spo`. The Spring application ID is `expo-spo-server`.
- When domain code arrives, follow the layout of the sibling Expo services: feature packages under `domain/<feature>` (`presentation`, `service`, `service/impl`, `repository`, `entity`) and shared code under `global`.
- One API, one service: each endpoint gets its own service interface and exactly one `*ServiceImpl` with `execute(...)`.
- Outgoing HTTP: use Spring `RestClient`; for fixed internal APIs of other Expo services, use `@HttpExchange` interfaces backed by `RestClient`. Do not add OpenFeign.
- Add a dependency only when the code that needs it lands in the same change. Security, JPA, Eureka, and HTTP client starters are not on the classpath yet.
