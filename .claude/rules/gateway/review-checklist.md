---
paths:
  - "gateway/**"
---

# Review Checklist

Check a diff in `gateway/` against this list. Report real risks first; keep style feedback minimal.

**Bugs**
- Missing `await` on async calls
- Unhandled `EurekaService.getInstances()` rejection (must map to 502, not leak as an unhandled 500)
- Missing exception handling
- Incorrect HTTP status codes (check `.claude/rules/gateway/architecture.md`'s Error Contract table)

**Security (gateway-specific)**
- JWT verification missing an explicit `algorithms: ['RS256']` (alg-confusion risk)
- `X-User-Id` / `X-User-Role` not deleted at the start of `JwtAuthGuard.canActivate` (client could
  spoof identity or role),
  or any other decoded JWT claim forwarded as a custom header (see `.claude/rules/gateway/security.md`)
- Hardcoded JWT keys, Eureka URLs, or Config Server URLs
- `process.env` read outside `src/bootstrap/env.ts`
- JWTs, keys, or the Config Server response body logged

**Metrics**
- A new metric label with unbounded values (raw path, user id, token, query string)
- `gateway_upstream_healthy_instances` written anywhere other than `UpstreamHealthPoller`, or the
  poller touching `gateway_eureka_lookup_*`
- `/metrics` exposed on the public listener, or `METRICS_HOST` defaulting to `0.0.0.0`
- A metrics/poller failure that can throw into the request path or stop the gateway

**Missing tests**
- New guard/service/controller without tests
- Route-resolution test using only non-overlapping prefixes (doesn't prove longest-prefix-wins)
- Failure cases not tested (no healthy instance, Eureka lookup failure, invalid JWT, rate limit)

**Performance**
- Blocking I/O inside async context
- Repeated `getInstances()` calls inside a loop instead of once, filtered/picked

**Gateway-specific structural risks**
- A module and the service it provides importing a DI token from each other (circular import —
  see `.claude/rules/gateway/architecture.md`)
- `EurekaModule.forRootAsync()`/`ThrottlerModule.forRootAsync()` called more than once
- A new gateway-owned endpoint not added to `GATEWAY_OWNED_PATHS` in `proxy.controller.ts`
- A new dependency that's pure ESM (check `npm view <pkg> type`)

## Known Failure Modes

Check these first when a bug smells related.

- **Circular import → `undefined` DI token**: Nest's "can't resolve dependencies... argument at
  index [N] appears to be undefined at runtime" almost always means two files are importing a
  token/class from each other. Fix by extracting the shared symbol to its own file (see
  `gateway-config.tokens.ts` for the precedent).
- **Pure-ESM dependency breaking `require()`**: a Jest "Unexpected token 'export'" parse failure,
  or a runtime `ERR_REQUIRE_ESM`, from a `node_modules` package means it ships pure ESM. Check
  `npm view <pkg> type` and pin to the last CJS-compatible version if one exists.
- **`EurekaModule.forRootAsync()` called twice**: starts a second, independent
  registration/heartbeat loop. Any new module needing `EurekaService` should import
  `EurekaClientModule`, not call `forRootAsync` itself.
