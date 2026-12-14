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

## Phase 2: Event ingestion ✅

| Item | Status |
|---|---|
| `POST /api/v1/events` with API-key auth, validation, 256 KB limit | ✅ |
| Idempotency keys (same key returns the same result, different payload returns 409) | ✅ optional header |
| Transactional outbox | ✅ |
| List and get events | ✅ cursor pagination, `event_name` filter |
| Batch ingestion, per-event schemas, `occurred_at`, key `last_used_at` | ❌ |

## Phase 3: Workflow management ✅

| Item | Status |
|---|---|
| Create, edit, archive, list workflows | ✅ owners write, members read |
| Immutable versions, history, rollback by moving the active-version pointer | ✅ |
| Workflow configuration validation | ✅ per-type action registry, 1 to 10 actions |
| Event matching | ✂️ exact `event_name` match only |
| Payload conditions, action templates, webhook headers, SSRF blocking | ❌ |

## Phase 4: RabbitMQ and worker engine ✅

| Item | Status |
|---|---|
| Outbox publisher with publisher confirms | ✅ `FOR UPDATE SKIP LOCKED` batches |
| Queues, consumers, acknowledgements, prefetch, bounded worker pools | ✅ one queue plus a dead-letter queue |
| `ActionExecutor` interface and registry | ✅ `Execute` added to the action registry |
| Webhook and email (Mailpit) executors | ✅ |
| Slack and delay executors | ❌ can be added through the action registry |
| Parallel actions, idempotent processing on redelivery | ✅ |
| Webhook HMAC signing, exactly-once delivery, per-tenant queues | ❌ |

## Phase 5: Retry and recovery ✅

| Item | Status |
|---|---|
| Retry policy: exponential backoff, jitter, max attempts | ✅ fixed policy: 5 attempts, 2s to 16s with jitter |
| PostgreSQL-based retry scheduler | ✅ `next_attempt_at` and a retry loop in the worker |
| Attempt history; successful actions never re-run | ✅ `action_attempts` table |
| Manual retry, dead-letter handling | ✅ owner-only retry endpoint; dead-letter queue kept for poison messages |
| Stuck-job recovery and action timeouts | ✅ leases with `locked_until`, 30-second attempt cap |
| Per-workflow retry policy, circuit breaker | ❌ |

## Phase 6: Dashboard ✅

| Item | Status |
|---|---|
| Login, register, organization switcher | ✅ |
| API key management, event explorer | ✅ |
| Workflow list, editor, version history | ✅ form-based editor with rollback |
| Executions, action status | ✅ live updates while running |
| Attempt history, manual retry | ✅ |
| Analytics | ✅ live charts per organization: runs over time, success rate, runs by workflow, retry outcomes, top failing actions |
| Platform admin dashboard | ✅ read-only, all companies: totals, runs over time, runs by company, company table |
| Dark theme | ✅ |
| Organization settings | ✅ owners rename the organization; everyone sees the member list |

## Phase 7: Rate limiting and observability ✅

| Item | Scope |
|---|---|
| Redis token-bucket rate limiting per tenant, 429 with `Retry-After` | ✅ atomic Lua script, per organization, configurable rate and burst |
| Fallback when Redis is unavailable | ✅ in-memory buckets per API server, logged once |
| Prometheus metrics and a Grafana dashboard | ✅ API and worker metrics on internal ports, provisioned dashboard |
| OpenTelemetry and Jaeger tracing | ❌ skipped for time; request IDs in logs cover single-request debugging |
| Loki | ❌ |

## Phase 8: Testing, documentation and demo 🟡

| Item | Scope |
|---|---|
| Unit and integration tests, including tenant isolation, idempotency and retries | ✅ Testcontainers against real Postgres, Redis and RabbitMQ |
| Playwright end-to-end | ✅ main flow and tenant isolation, run in CI against the real backend |
| Load test | ✅ k6 script; 1,000 events/s with p95 8 ms and no errors; results in the README |
| Retention cleanup | ✅ hourly job in the worker, 7 days by default, batched deletes |
| Architecture diagram, ER diagram, API documentation | ✅ Mermaid diagrams in ARCHITECTURE.md, reference in docs/API.md |
| Deployment | 🟡 free-tier demo |

## Changelog

| Date | Change |
|---|---|
| 2026-12-13 | Infrastructure, Go API foundation, database layer |
| 2026-12-14 | Frontend skeleton, CI, documentation; scope agreed |
| 2026-12-14 | Phase 1: registration, sessions, login, logout, `/me`, organization membership, API keys |
| 2026-12-14 | Phase 2: event ingestion, idempotency keys, transactional outbox, event listing |
| 2026-12-14 | Phase 3: workflows with immutable versions, rollback and action config validation |
| 2026-12-14 | Phase 4: worker process, outbox publisher, RabbitMQ consumer, webhook and email execution |
| 2026-12-15 | Dashboard: auth, events, workflows, executions, API keys; executions read API |
| 2026-12-15 | Phase 5: retries with backoff, leases, attempt history, manual retry |
| 2026-12-15 | Demo seed for 6 companies with live traffic; stats API; platform admin; dark theme with charts |
| 2026-12-15 | Retention job for old events and expired sessions; seed rate and webhook URL options |
| 2026-12-15 | Phase 6 done: organization settings (rename, members) |
| 2026-12-15 | Per-organization event rate limiting with Redis and an in-memory fallback |
| 2026-12-15 | Phase 7 done: Prometheus metrics and a Grafana dashboard |
| 2026-12-15 | Playwright end-to-end tests in CI, k6 load test with results, diagrams and API reference |
