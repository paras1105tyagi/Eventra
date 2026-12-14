# Eventra project progress

Eventra is scoped as a strong SDE-1 portfolio project: everything that makes the system interesting to discuss (asynchronous processing, reliability, multi-tenancy, extensibility) is kept, and operational polish is simplified or cut.

Legend: ✅ done · 🚧 in progress · ⏳ not started · ✂️ simplified · ❌ cut · 🟡 optional

## Phase 0: Foundation ✅

| Milestone | Status |
|---|---|
| M0.1 Docker Compose infrastructure, `.env`, Makefile | ✅ |
| M0.2 Go API: Chi, slog, config, middleware, timeouts, graceful shutdown, tests | ✅ |
| M0.3 Database: pgx pool, `/readyz`, Goose migrations, sqlc, Testcontainers | ✅ |
| M0.4 React frontend skeleton (Vite, TypeScript, Tailwind) | ✅ |
| M0.5 GitHub Actions CI and documentation | ✅ |

## Phase 1: Authentication and tenants ✅

| Item | Status |
|---|---|
| Register, login, logout, Argon2id password hashing | ✅ |
| Server-side sessions in Postgres, secure cookies, expiry, revocation | ✅ |
| CSRF protection | ✂️ `SameSite=Lax` cookie plus JSON-only endpoints, no CSRF token |
| Organizations and membership (a user can belong to several) | ✅ |
| Roles | ✂️ `owner` and `member` only |
| API keys: generate, hash, show once, revoke | ✅ |
| API key rotation, live/test keys | ❌ revoke and create a new key instead |
| Tenant isolation in every query, with tests | ✅ |
| PostgreSQL Row-Level Security | ❌ documented as a future improvement |
| Email verification, password reset | ❌ |

## Phase 2: Event ingestion ⏳

| Item | Scope |
|---|---|
| `POST /api/v1/events` with API-key auth, validation, 256 KB limit | Keep |
| Idempotency keys (same key returns the same result, different payload returns 409) | Keep |
| Transactional outbox | Keep |
| List and get events | Keep |

## Phase 3: Workflow management ⏳

| Item | Scope |
|---|---|
| Create, edit, archive, list workflows | Keep |
| Immutable versions, history, rollback by moving the active-version pointer | Keep |
| Workflow configuration validation | Keep |
| Event matching | ✂️ exact `event_name` match only |

## Phase 4: RabbitMQ and worker engine ⏳

| Item | Scope |
|---|---|
| Outbox publisher with publisher confirms | Keep |
| Queues, consumers, acknowledgements, prefetch, bounded worker pools | Keep |
| `ActionExecutor` interface and registry | Keep |
| Webhook, email (Mailpit) and delay executors | Keep |
| Slack executor | ✂️ via Slack incoming-webhook URL |
| Parallel actions, idempotent processing on redelivery | Keep |

## Phase 5: Retry and recovery ⏳

| Item | Scope |
|---|---|
| Retry policy: exponential backoff, jitter, max attempts | Keep |
| PostgreSQL-based retry scheduler | Keep |
| Attempt history; successful actions never re-run | Keep |
| Manual retry, dead-letter handling | Keep |
| Stuck-job recovery and action timeouts | ✂️ one recovery loop for actions stuck in `running` |

## Phase 6: Dashboard ⏳

| Item | Scope |
|---|---|
| Login, register, organization switcher | Keep |
| API key management, event explorer | Keep |
| Workflow list, editor, version history | ✂️ form-based editor |
| Executions, action status, attempt history, manual retry | Keep |
| Analytics | ✂️ a few counts and one chart |
| Organization settings | ✂️ rename and list members |

## Phase 7: Rate limiting and observability ⏳

| Item | Scope |
|---|---|
| Redis token-bucket rate limiting per tenant, 429 with `Retry-After` | Keep |
| Fallback when Redis is unavailable | ✂️ basic in-memory limit |
| Prometheus metrics and a Grafana dashboard | Keep |
| OpenTelemetry and Jaeger tracing | 🟡 |
| Loki | ❌ |

## Phase 8: Testing, documentation and demo ⏳

| Item | Scope |
|---|---|
| Unit and integration tests, including tenant isolation, idempotency and retries | Keep |
| Playwright end-to-end | ✂️ one or two tests of the main flow |
| Load test | ✂️ one k6 script, results in the README |
| 90-day retention cleanup | ✂️ one scheduled delete job |
| Architecture diagram, ER diagram, API documentation | Keep |
| Deployment | 🟡 free-tier demo |

## Changelog

| Date | Change |
|---|---|
| 2026-12-13 | Infrastructure, Go API foundation, database layer |
| 2026-12-14 | Frontend skeleton, CI, documentation; scope agreed |
| 2026-12-14 | Phase 1: registration, sessions, login, logout, `/me`, organization membership, API keys |
