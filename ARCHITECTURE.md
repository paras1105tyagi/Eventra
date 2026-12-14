# Eventra architecture

This document describes how Eventra is structured and why. Sections marked **planned** describe the target design for phases not yet built.

## 1. Overview

Eventra is a **modular monolith**: one Go codebase, split into modules with clear boundaries, deployed as two processes that share code.

| Process | Responsibility | Status |
|---|---|---|
| `cmd/api` | REST API for customer applications and the dashboard | Built |
| `cmd/worker` | Consumes RabbitMQ messages and executes workflow actions | Planned (Phase 4) |

Modules talk to each other through Go function calls and interfaces, never over the network. This keeps the system simple to run and debug while still allowing a module to be extracted later if it ever needed to scale independently.

## 2. Request flow

### Current

```text
client ──► http.Server (timeouts) ──► Chi router
                                        ├─ RequestID
                                        ├─ request logger (slog)
                                        ├─ Recoverer
                                        └─ handler ──► Postgres (pgx pool)
```

Organization routes (`/api/v1/orgs/{orgID}/...`) add two middlewares before the handler:

```text
RequireSession ──► RequireOrganizationMember ──► handler
 (cookie → user, 401)   (user in org? → membership + role, 404)
```

### Target event flow (planned)

```text
customer app
   │  POST /api/v1/events  (API key, Idempotency-Key)
   ▼
API ── one transaction ──► events + outbox_events  ──► 202 Accepted
                                     │
                     outbox publisher (publisher confirms)
                                     ▼
                         RabbitMQ: event.processing
                                     │
                              worker: match workflows,
                              create executions + actions
                                     ▼
                         RabbitMQ: action.execution
                                     │
                      worker pool ──► ActionExecutor registry
                                       ├─ WebhookExecutor
                                       ├─ EmailExecutor
                                       ├─ SlackExecutor
                                       └─ DelayExecutor
                                     │
                       failure ──► Postgres retry schedule ──► action.retry
```

## 3. Backend structure

Code is organised **by feature (module), not by layer**. Each module is one Go package; its handler and service are files inside that package. This keeps implementation details unexported, so the compiler enforces module boundaries.

```text
internal/
├── apikeys/     organization API keys: create, list, revoke
├── auth/        passwords, registration, sessions, membership middleware
├── config/      typed settings loaded and validated at startup
├── database/    pgx pool creation; db/ holds sqlc-generated code
├── httpapi/     router, health checks, request logging
├── httpjson/    JSON request decoding and error responses
└── testutil/    Testcontainers Postgres for integration tests
```

Planned modules: `events`, `workflows`, `executions`, `actions`, `queue`, `scheduler`, `ratelimit`.

### Layers inside a module

| Layer | Responsibility |
|---|---|
| Handler | Parse and validate the HTTP request, call the service, write the response |
| Service | Coordinate one use case; holds business rules |
| Queries | Database access through sqlc-generated functions |

Handlers never contain business logic, and services never know about HTTP.

## 4. Key design decisions

### Configuration
All settings come from environment variables and are loaded once by `config.Load()`, which applies defaults and validates every value. The process refuses to start on invalid configuration (fail fast). Code never reads environment variables directly, and secrets such as `DATABASE_URL` are never logged.

### Dependency injection
`main` creates every dependency (config, logger, database pool) and passes it into the components that need it through constructors. There are no global variables. This makes every component testable with fakes.

### Interfaces defined by their consumers
Interfaces are small and live in the package that uses them, describing only the behaviour it needs. Example: `httpapi.Pinger` has a single `Ping` method. The real `*pgxpool.Pool` satisfies it in production and a fake satisfies it in tests, so the readiness handler can be tested without a database.

### Health checks
| Endpoint | Question | Checks |
|---|---|---|
| `GET /healthz` | Is the process alive? (liveness) | Nothing external |
| `GET /readyz` | Can it serve traffic? (readiness) | Pings Postgres with a 2s timeout |

They are separate so a database outage makes the instance stop receiving traffic instead of being restarted in a loop, which would not fix the database.

### HTTP server hardening
- Explicit timeouts: `ReadHeaderTimeout` 5s (slowloris protection), `ReadTimeout` 15s, `WriteTimeout` 15s, `IdleTimeout` 60s.
- Graceful shutdown on SIGINT/SIGTERM: stop accepting connections, let in-flight requests finish for up to 10s, then close the database pool.
- Request logs record method, path, status, size, duration and request ID. Query strings are never logged, since they can contain secrets.

### Database access
- **pgx** connection pool, verified with a ping at startup.
- **Goose** migrations in `backend/migrations`, numbered sequentially, each with Up and Down sections. Applied migrations are never edited; changes go in a new migration.
- **sqlc** generates typed Go functions from plain SQL in `backend/queries`, checked against the schema at generation time. Generated code is committed, and CI fails if it is out of date.
- Timestamps are stored in UTC.

### Authentication
- **Passwords:** Argon2id (m=19 MiB, t=2, p=1) with a random salt, stored in PHC format and compared in constant time.
- **Sessions:** server-side, chosen over JWT so logout and revocation take effect immediately. Login creates a random 32-byte token; the browser keeps it in a cookie and the `sessions` table stores only its SHA-256 hash, with a 7-day expiry.
- **Cookie:** `HttpOnly`, `SameSite=Lax`, `Path=/`, and `Secure` in production.
- **Login:** a wrong password and an unknown email return the same error, and an unknown email still runs Argon2id against a dummy hash so response times match. Login always issues a new token and revokes the browser's previous session (session fixation).
- **CSRF:** two layers, without a separate token. `SameSite=Lax` stops browsers sending the session cookie on cross-site POST, PUT and DELETE requests. Every state-changing endpoint also requires `Content-Type: application/json`, which an HTML form on another site cannot send and which triggers a CORS preflight that the API never approves.

### API keys
For machine clients. A key is `eventra_` plus 32 random bytes; only its SHA-256 hash and a short display prefix are stored, so the full key is shown once, at creation. Revoking sets `revoked_at` instead of deleting the row. Only owners can create or revoke keys; members can list them.

### Multi-tenancy
Shared database and shared tables, with an `organization_id` column on every tenant-owned row. Isolation is enforced in two layers:
1. `RequireOrganizationMember` checks that the user belongs to the organization in the URL and puts the membership in the request context.
2. Every query filters by the organization ID taken from that verified membership, never from raw input.

A request for an organization the user does not belong to returns 404 rather than 403, so it does not reveal that the organization exists. Tests show one organization cannot list or revoke another's API keys. PostgreSQL Row-Level Security is a possible future improvement.

### Reliability (planned)
- **Transactional outbox:** an event and its outbox record are written in the same transaction, so an accepted event is never lost even if RabbitMQ is down.
- **At-least-once delivery:** RabbitMQ may redeliver, so processing is idempotent.
- **Retries:** per-workflow policy with exponential backoff and jitter; only failed actions are retried, and every attempt is kept.

## 5. Local infrastructure

`infrastructure/docker-compose.yml` runs Postgres 18, Redis 8, RabbitMQ 4 (with management UI) and Mailpit. Every service has a healthcheck, data lives in named volumes, and all ports bind to `127.0.0.1` only. The API and frontend run directly on the host.

## 6. Frontend

React + TypeScript (strict) + Vite + Tailwind CSS. In development, Vite proxies `/api`, `/healthz` and `/readyz` to the Go API, so the browser sees a single origin. This lets session cookies use `SameSite` without any CORS configuration.

## 7. Testing

| Kind | Tooling | Example |
|---|---|---|
| Unit | `testing`, table-driven tests | config validation |
| HTTP | `httptest` with fakes | `/healthz`, `/readyz` |
| Integration | Testcontainers (real Postgres 18) | database pool connects |

Tests run with the race detector. `go test -short` skips integration tests.

## 8. CI

GitHub Actions runs on every push to `main` and every pull request:

| Job | Steps |
|---|---|
| Backend | gofmt check, `go vet`, `sqlc diff`, `go test -race`, build |
| Migrations | Goose up, reset, up against a real Postgres 18 service |
| Frontend | `npm ci`, oxlint, typecheck, build |
