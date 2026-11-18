---
paths:
  - "src/main/resources/db/migration/**"
  - "src/main/kotlin/**/repository/**"
  - "src/main/kotlin/**/entity/**"
---

# Database

- Flyway owns the dedicated `spo` schema (`spring.flyway.default-schema: spo`), including `spo.flyway_schema_history`. It creates the schema when it is missing.
- Put schema changes in new versioned scripts under `src/main/resources/db/migration`. Never edit a migration that has been merged.
- Do not read or write another service's database; use that service's API.
