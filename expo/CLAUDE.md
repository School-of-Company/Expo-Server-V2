@AGENTS.md

Treat skill examples as examples; check the current Kotlin source when an example differs from it.

Service rule (see `.claude/rules/architecture.md`): one API = one service interface + one `*ServiceImpl` with `execute(...)`. Do not add a second endpoint's method to an existing service.
