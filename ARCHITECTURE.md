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

Code is organised **by feature (module), not by layer**. Each module is one Go package; its handler, service and repository are files inside that package. This keeps implementation details unexported, so the compiler enforces module boundaries.

```text
internal/
├── config/      typed settings loaded and validated at startup
├── database/    pgx pool creation; db/ holds sqlc-generated code
└── httpapi/     router, middleware and handlers
```

Planned modules: `auth`, `tenant`, `events`, `workflows`, `executions`, `actions`, `queue`, `scheduler`, `ratelimit`.

### Layers inside a module

| Layer | Responsibility |
|---|---|
| Handler | Parse and validate the HTTP request, call the service, write the response |
| Service | Coordinate one use case; holds business rules |
| Repository | Database access, wrapping sqlc-generated queries |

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

### Multi-tenancy (planned)
Shared database and shared tables, with a `tenant_id` column on every tenant-owned row. Every query filters by tenant, and tests prove one tenant cannot read another's data.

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
