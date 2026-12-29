This repository holds every Expo backend service in one place. Each top-level folder is one service
with its own build, its own rules and its own deployment. There is no root build.

| Folder | Stack | Notes |
|---|---|---|
| `gateway` | NestJS (npm) | Proxy, JWT check, rate limit |
| `gateway-go` | Go | Replacement for `gateway`. Do not deploy it yet; see its `README.md`. Its rules are `security.md` and `logging.md` in `.claude/rules/gateway/` |
| `config` | NestJS (npm) | Serves configuration to the other services |
| `user` | Kotlin, Spring Boot (Gradle) | |
| `expo` | Kotlin, Spring Boot (Gradle) | |
| `form` | NestJS (pnpm) | |
| `application` | Kotlin, Spring Boot (Gradle) | |
| `attendance` | Kotlin, Spring Boot (Gradle) | Deployed on the server as `attention` |
| `notification` | NestJS (pnpm) | |
| `excel` | Kotlin, Spring Boot (Gradle) | Deployed on the server as `report` |
| `spo` | Kotlin, Spring Boot (Gradle) | |
| `monitoring` | Rust (`digest-rs`) | |

## Work inside one folder

- Service rules live in `.claude/rules/<folder>/` (`.claude/rules/user/`, `.claude/rules/gateway/`, ...).
  Before you change a service, read the files there whose `paths` match the files in scope. They hold
  that service's architecture, contracts, logging, database and run commands.
- Shared rules are the files directly under `.claude/rules/`. When a service rule and a shared rule
  differ, the service rule wins for files in that folder.
- File paths and commands written inside a service rule are relative to that service's folder.
- Run build, test and lint commands from inside the service folder (`cd user && ./gradlew test`).
- The service rules were written when each service had its own repository. Where they say "this
  repository", read "this folder". Where they name another repository (`Expo-Config-Server`,
  `Expo-Gateway`), read the matching folder.
- Change one service per pull request. Do not change another folder unless the task asks for it. Each
  service checks the pull request title against its own scope list, so a pull request that touches two
  services cannot satisfy both.

## Tests and reports

- Write and run unit tests for core business logic. Avoid regression and integration tests; when one is necessary during development, write and run it, then delete it before committing so that it is not part of the final deliverable.
- This test-authoring policy does not restrict CI or coverage discovery. Keep each module's normal test command; do not add test allowlists.
- Write final reports in clear language inspired by ASD-STE100, with detail appropriate to the task.

## Git

- Never commit keys or secrets.
- Branch from `origin/develop`. Never commit to `main` or `develop`. Commit with the `git-commit` skill
  and open pull requests into `develop` with the `write-pr` skill. No AI co-author trailer.
- Obtain user approval before committing, pushing, creating a pull request, or merging.
- Commits use `type(scope): Korean description`. Pull request titles use `[scope] Korean description`.
  Use the scope vocabulary of the service you change; see `.claude/shared/commit-conventions.md`.
- `main` moves only through a `develop` → `main` release pull request. Every push to `main` deploys each
  service whose folder changed, so a new required environment variable must be on the server before the
  change reaches `main`.
- Open an issue before a contract change between services and record the decision there.
- Release tags are `<folder>/vX.Y.Z` (for example `user/v2.15.0`).

## CI and deployment

- Workflows live in the root `.github/workflows/` as `<folder>-<name>.yml`. Each one runs only when its
  folder changes. Do not add workflows inside a service folder; GitHub does not run them there.
- `ci-ok` is the single required check. It waits for the other checks on the commit and fails when one of
  them fails.
- `<folder>/.github/scripts/` holds scripts that the service's own workflows call. Keep them there.
