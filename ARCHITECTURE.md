# Eventra architecture

This document describes how Eventra is structured and why. The HTTP API is documented in [docs/API.md](docs/API.md).

## 1. Overview

Eventra is a **modular monolith**: one Go codebase, split into modules with clear boundaries, deployed as two processes that share code.

| Process | Responsibility | Status |
|---|---|---|
| `cmd/api` | REST API for customer applications and the dashboard | Built |
| `cmd/worker` | Publishes the outbox to RabbitMQ, consumes events and executes workflow actions | Built |

```mermaid
flowchart LR
    app([Customer backend])
    user([Dashboard user])

    subgraph api [cmd/api]
        ingest[POST /api/v1/events<br/>API key, rate limit]
        rest[REST API<br/>session cookie]
    end

    subgraph worker [cmd/worker]
        publisher[Outbox publisher]
        consumer[Event consumer<br/>10 goroutines]
        retries[Retry loop]
        retention[Retention job]
    end

    pg[(PostgreSQL)]
    redis[(Redis)]
    queue[[RabbitMQ<br/>eventra.events]]
    dead[[eventra.events.dead]]
    hooks([Customer webhooks])
    smtp([SMTP])
    prom[Prometheus] --> grafana[Grafana]

    app --> ingest
    user --> rest
    ingest -- token bucket --> redis
    ingest -- event + outbox row<br/>one transaction --> pg
    rest --> pg
    publisher -- unpublished rows --> pg
    publisher -- publish with confirms --> queue
    queue --> consumer
    queue -. failed twice .-> dead
    consumer -- executions, action runs --> pg
    consumer --> hooks
    consumer --> smtp
    retries -- due actions --> pg
    retries --> hooks
    retention -- old events --> pg
    prom -. scrape :9464 .-> api
    prom -. scrape :9465 .-> worker
```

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

### Event flow

Ingestion, publishing, execution and retries are built.

```text
customer app
   │  POST /api/v1/events  (API key, Idempotency-Key)
   ▼
API ── one transaction ──► events + outbox  ──► 202 Accepted
                                 │
          worker: outbox publisher (FOR UPDATE SKIP LOCKED, publisher confirms)
                                 ▼
                  RabbitMQ queue: eventra.events ──(fails twice)──► eventra.events.dead
                                 │  prefetch 10, manual ack
                                 ▼
          worker: event consumer (10 goroutines)
             1. load the event
             2. match workflows: same org, enabled, not archived, active version's event_name
             3. one transaction: executions + action_runs (idempotent per event and workflow)
             4. claim due actions (lease) and run them in parallel through the action registry
                   ├─ webhook ─► POST to the customer's URL
                   └─ email   ─► SMTP (Mailpit locally)
             5. record the attempt: succeeded, retry later, or failed; ack the message

          worker: retry loop (every second)
             claim actions whose next_attempt_at has passed, or whose lease expired, and run them
```

### Data model

Every tenant-owned table carries `organization_id`, and every query filters by it. Deleting an event cascades to everything it produced, which is what the retention job relies on.

```mermaid
erDiagram
    organizations ||--o{ organization_members : has
    users ||--o{ organization_members : joins
    users ||--o{ sessions : has
    organizations ||--o{ api_keys : owns
    organizations ||--o{ events : receives
    api_keys |o--o{ events : "sent by"
    events ||--|| outbox : "queued by"
    organizations ||--o{ workflows : owns
    workflows ||--|{ workflow_versions : "has versions"
    workflows |o--o| workflow_versions : "active version"
    events ||--o{ executions : triggers
    workflow_versions ||--o{ executions : "runs as"
    executions ||--|{ action_runs : has
    action_runs ||--o{ action_attempts : "attempt history"

    organizations {
        uuid id PK
        text name
    }
    users {
        uuid id PK
        citext email UK
        text password_hash "argon2id"
        bool is_platform_admin
    }
    organization_members {
        uuid organization_id PK, FK
        uuid user_id PK, FK
        text role "owner or member"
    }
    sessions {
        bytea token_hash PK "SHA-256 of the cookie"
        uuid user_id FK
        timestamptz expires_at
    }
    api_keys {
        uuid id PK
        uuid organization_id FK
        text prefix
        bytea key_hash UK "SHA-256"
        timestamptz revoked_at
    }
    events {
        uuid id PK
        uuid organization_id FK
        uuid api_key_id FK
        text event_name
        jsonb payload
        text idempotency_key "unique per organization"
        bytea request_hash
        timestamptz received_at
    }
    outbox {
        uuid id PK
        uuid event_id FK
        timestamptz published_at "null until sent"
    }
    workflows {
        uuid id PK
        uuid organization_id FK
        text name
        bool enabled
        uuid active_version_id FK
        timestamptz archived_at
    }
    workflow_versions {
        uuid id PK
        uuid workflow_id FK
        int version
        text event_name
        jsonb actions
    }
    executions {
        uuid id PK
        uuid organization_id FK
        uuid event_id FK
        uuid workflow_version_id FK
        text status "running, succeeded, failed"
    }
    action_runs {
        uuid id PK
        uuid execution_id FK
        text type "webhook or email"
        jsonb config
        text status "pending, running, succeeded, failed"
        int attempts
        timestamptz next_attempt_at
        timestamptz locked_until "lease while running"
    }
    action_attempts {
        uuid id PK
        uuid action_run_id FK
        int attempt
        text status
        text error
    }
```

## 3. Backend structure

Code is organised **by feature (module), not by layer**. Each module is one Go package; its handler and service are files inside that package. This keeps implementation details unexported, so the compiler enforces module boundaries.

```text
internal/
├── actions/     action type registry: webhook and email validation and execution
├── apikeys/     organization API keys and the API-key middleware
├── auth/        passwords, registration, sessions, membership and owner middleware
├── config/      typed settings loaded and validated at startup
├── database/    pgx pool creation; db/ holds sqlc-generated code
├── events/      event ingestion, idempotency, outbox, event listing
├── executions/  event processing, plus the read API for executions and action runs
├── httpapi/     router, health checks, request logging
├── httpjson/    JSON request decoding and error responses
├── metrics/     internal /metrics server for Prometheus
├── organizations/ organization rename and member list
├── outbox/      outbox publisher loop
├── queue/       RabbitMQ connection, topology, publishing with confirms
├── ratelimit/   per-organization token buckets in Redis, with an in-memory fallback
├── retention/   hourly cleanup of old events and expired sessions
├── stats/       dashboard aggregates per organization and across the platform
├── testutil/    Testcontainers Postgres for integration tests
├── worker/      RabbitMQ consumer: ack, requeue or dead-letter
└── workflows/   workflows, immutable versions, rollback
```

Planned modules: `scheduler`, `ratelimit`.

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
- **Passwords:** Argon2id (m=19 MiB, t=2, p=1) with a random salt, stored in PHC format and compared in constant time. At most 8 hashes run at once (fewer on smaller machines) and the rest wait, because each one needs 19 MiB: without the cap, a few hundred simultaneous logins ran the API out of memory.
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

### Platform admin
Eventra's own operators need to see every company; client users never do. This is kept separate from tenant access:
- `users.is_platform_admin` marks an operator. No API endpoint can set it; it is set directly in the database (the seed does this for `admin@eventra.dev`).
- `/api/v1/admin/*` routes sit behind `RequireSession` and `RequirePlatformAdmin`. Anyone else gets 404, so the routes are not discoverable.
- Admin routes are read-only and return aggregates only: counts and success rates per organization, never payloads, workflow names or webhook URLs.
- A platform admin is not a member of any organization, so the tenant API (`/orgs/{id}/...`) still returns 404 for them. Seeing a company's details would need an explicit, audited "support access" feature, which is out of scope.

### Dashboard stats
`GET /orgs/{id}/stats?range=1h|24h|7d` and `GET /admin/stats` aggregate in SQL with `count(*) FILTER (...)`. The time series uses `generate_series` plus `date_bin` and a `LEFT JOIN`, so empty minutes or hours return zero instead of disappearing from the chart. The organization version filters by the verified membership like every other tenant query; the platform version passes no organization filter. All charts are computed from real rows; nothing is pre-aggregated, which is fine at demo scale and would move to rollup tables at high volume.

### Event ingestion
- Customers send `POST /api/v1/events` with `Authorization: Bearer <api key>`. The organization comes from the key, never from the request body.
- `event_name` must match `^[a-z0-9][a-z0-9._-]{0,99}$`; `payload` must be a JSON object. The whole body is limited to 256 KB.
- The payload is kept as raw JSON (`json.RawMessage`) and stored as JSONB, so numbers are never re-encoded or rounded.
- **Idempotency:** an optional `Idempotency-Key` header (printable ASCII, up to 255 characters). A unique `(organization_id, idempotency_key)` constraint and `INSERT ... ON CONFLICT DO NOTHING` let Postgres guarantee one event per key, even for concurrent retries. A SHA-256 hash of the event name and compacted payload is stored, so a retry with the same request returns the original event (200), and the same key with a different request returns 409. A new event returns 202.
- **Transactional outbox:** the event and its `outbox` row are written in one transaction, so an accepted event can never be lost before it is published. A partial index on unpublished rows keeps the publisher's lookup fast.
- **Rate limiting:** each organization gets a token bucket in Redis: `EVENT_RATE_LIMIT_BURST` tokens (default 100), refilled at `EVENT_RATE_LIMIT_PER_SECOND` (default 20). Each event takes a token; with none left the API answers 429 with `Retry-After` in seconds, and `X-RateLimit-Limit` / `X-RateLimit-Remaining` headers on every response. The check runs after the API key is verified, so the limit is per organization, not per IP or per key. The bucket update is one Lua script, which Redis runs atomically, so concurrent API servers cannot over-spend a bucket, and it uses Redis's clock so servers with skewed clocks agree. Each bucket expires once it would be full again, so idle tenants cost no memory. If Redis fails or takes over 200 ms, the API falls back to an in-memory bucket per organization and logs it once; limits then apply per API server instead of globally until Redis recovers. Rejected events are never stored.
- **Listing:** cursor pagination (`id < cursor`, newest first). UUIDv7 IDs are time-ordered, so the cursor is just the last ID. The list omits payloads; one event is fetched with its payload by ID.

### Workflows
- A workflow says: when an event with this exact `event_name` arrives, run these actions (1 to 10, webhook or email).
- **Immutable versions:** `workflows` holds the name, the enabled flag and a pointer to the active version. Every edit inserts a new `workflow_versions` row with the trigger and actions, and moves the pointer. Old versions never change, so executions can record exactly which version ran, and an edit during a retry cannot change what is being retried.
- **Rollback** moves the pointer back to an older version. The next edit still gets the next number.
- **Concurrent edits** lock the workflow row (`SELECT ... FOR UPDATE`), so version numbers are unique and consecutive.
- A composite foreign key `(id, active_version_id) → workflow_versions (workflow_id, id)` stops a workflow from pointing at another workflow's version.
- **Archive** instead of delete: an archived workflow is hidden and never runs, but its versions stay for execution history.
- **Action registry:** each action type validates and normalizes its own config behind an `Action` interface. Phase 4 adds execution to the same types, so a new action type is one new file.
- Only owners can create, edit, enable, archive or roll back workflows; members can view them.
- **SSRF protection:** with `APP_ENV=production` the worker refuses webhooks to private, loopback, link-local (including cloud metadata) and other reserved addresses. The check runs on the resolved IP at connection time, so a public name pointing at an internal address is caught too. `WEBHOOK_ALLOWED_HOSTS` lists exact `host:port` exceptions, used for the demo receiver. A refused address is a permanent failure, so it is not retried. Local development allows every address.

### Worker and reliability
- **Separate process.** `cmd/worker` runs the outbox publisher and the event consumer, so slow webhooks never affect API latency, and the two can scale independently.
- **Outbox publisher:** every second (immediately again if a batch was full) it claims up to 100 unpublished rows with `FOR UPDATE SKIP LOCKED`, publishes each event ID with **publisher confirms**, and marks the confirmed rows published in the same transaction. `SKIP LOCKED` lets several workers share the outbox without picking the same rows. If publishing fails partway, the confirmed rows are still marked and the rest wait for the next batch.
- **One queue, Postgres as state.** RabbitMQ carries only event IDs. Executions and action runs live in Postgres, which is the source of truth, so action-level work needs no second queue and no second outbox.
- **Manual acknowledgements and prefetch:** a message is acked only after its event is fully processed. Prefetch 10 and 10 consumer goroutines bound the work in flight.
- **At-least-once delivery, idempotent processing.** A crash after publishing but before marking, or after processing but before acking, delivers an event again. `UNIQUE (event_id, workflow_id)` on executions and per-action status mean a redelivery creates nothing new and only re-runs actions that never finished. Webhooks carry an `Eventra-Delivery-Id` header so receivers can drop duplicates.
- **Failure handling:** a processing error requeues the message once; a second failure sends it to the `eventra.events.dead` dead-letter queue, so a poison message cannot loop forever. Malformed messages go straight there. A failing action (for example a webhook returning 503) is not a processing error: it is recorded and retried as described below, and the message is acked. Known limitation: the broker's `redelivered` flag is also set when a worker shuts down or crashes holding a message, so that message then gets no second chance after one more failure. A per-message attempt counter (for example a quorum queue's delivery count) would fix this.
- **Webhooks:** `POST` with a 10-second timeout, redirects are not followed, any 2xx is success. Error messages drop the URL, because customer URLs can contain secrets.
- **Email:** plain-text SMTP with a 10-second deadline; the subject is RFC 2047 encoded so non-ASCII subjects survive.
- **Graceful shutdown:** on SIGTERM the worker stops consuming, lets in-flight events finish for up to 30 seconds, then closes connections. If the RabbitMQ connection drops, the worker exits with an error and relies on the process manager to restart it; unacked messages are redelivered.
- **Reading results:** `GET /api/v1/orgs/{orgID}/executions` lists executions newest first with cursor pagination and `status` and `event_id` filters. `GET /api/v1/orgs/{orgID}/executions/{id}` returns one execution with its action runs, including attempts and the last error. Both are scoped to the verified organization, so another organization's execution is a 404.
- **Retries:** an action that fails for a temporary reason (network error, timeout, 408, 425, 429 or 5xx) is retried up to 5 attempts, waiting 2, 4, 8 and 16 seconds with ±20% jitter so many failures do not retry in lockstep. Permanent failures (other 4xx, a redirect, invalid config, an SMTP 5xx reply) fail at once. Retries are scheduled in Postgres with `next_attempt_at`, not in RabbitMQ, so retry state lives next to the rest of the action state and survives restarts.
- **Claiming with leases:** every attempt, first or retry, starts by claiming the action run with `FOR UPDATE SKIP LOCKED`, setting it to `running` with `locked_until` two minutes ahead. An attempt is capped at 30 seconds, and a worker claims at most 10 actions at a time (the number it runs in parallel), so every claimed action starts right away and finishes inside its lease. Claiming more than that would let leases expire while actions wait for a free slot, and another worker would run them a second time. If a worker dies, the lease expires and the retry loop reclaims the action and redoes the same attempt number. Recording a result requires the attempt number to still match, so a worker that lost its lease cannot overwrite the new owner's result.
- **Attempt history:** every finished attempt is a row in `action_attempts` with its status, error and timing, written in the same transaction as the action run update.
- **Retention:** the worker runs a cleanup at start-up and then every hour. It deletes events older than `EVENT_RETENTION_DAYS` (default 7, which matches the longest dashboard range) in batches of 1,000, so no single statement holds locks for long. Foreign keys cascade, so each event takes its outbox row, executions, action runs and attempts with it; indexes on `events (received_at)` and `outbox (event_id)` keep both the search and the cascade fast. Expired sessions are deleted in the same pass. With the seed's live traffic at one event every 30 seconds, the database levels off at a few tens of megabytes instead of growing forever.
- **Closing an execution:** the transaction that records an action's final result first locks the execution row, then marks the execution succeeded or failed if no actions are left. Doing both in one transaction means a crash cannot leave an execution `running` forever, and the lock stops two actions finishing at the same moment from each assuming the other is still running.
- **Manual retry:** `POST /api/v1/orgs/{orgID}/executions/{id}/retry` (owners only) reopens a failed execution and gives its failed actions 5 more attempts. Succeeded actions never run again. Anything other than a failed execution returns 409.

### Metrics
- The API and the worker each serve Prometheus `/metrics` on a separate internal port (`:9464` and `:9465`), not on the public API port, so tenant activity is never exposed to customers.
- Each module owns its metrics: HTTP requests and latency (`httpapi`), events ingested (`events`), 429s (`ratelimit`), action attempts by type and outcome and their duration (`executions`), outbox rows published (`outbox`) and retention deletes (`retention`).
- The HTTP route label is the Chi route pattern (`/api/v1/orgs/{orgID}/events/{eventID}`), never the raw path, and unknown paths share one `unmatched` label. Raw paths contain IDs, and every distinct label value is a new time series in Prometheus. No metric carries an organization ID, for the same reason.
- Prometheus scrapes both every 5 seconds; Grafana is provisioned from files with the data source and an "Eventra overview" dashboard, so `make up` needs no clicking.

## 5. Local infrastructure

`infrastructure/docker-compose.yml` runs Postgres 18, Redis 8, RabbitMQ 4 (with management UI), Mailpit, Adminer, Prometheus and Grafana. Every service has a healthcheck, data lives in named volumes, and all ports bind to `127.0.0.1` only. The API and frontend run directly on the host.

### Production

`infrastructure/docker-compose.prod.yml` runs the whole system on one server, including the API, worker, migrations and demo traffic as containers. Caddy is the only public entry point: it terminates HTTPS, serves the built frontend and forwards `/api` and `/grafana`, so the browser still sees one origin. See [docs/DEPLOY.md](docs/DEPLOY.md).

## 6. Frontend

React + TypeScript (strict) + Vite + Tailwind CSS, dark theme, Recharts for charts and lucide-react for icons. Client users land on their organization's overview; platform admins land on `/admin`. The overview and admin pages poll their stats endpoint every 5 seconds. In development, Vite proxies `/api`, `/healthz` and `/readyz` to the Go API, so the browser sees a single origin. This lets session cookies use `SameSite` without any CORS configuration.

## 7. Testing

| Kind | Tooling | Example |
|---|---|---|
| Unit | `testing`, table-driven tests | config validation |
| HTTP | `httptest` with fakes | `/healthz`, `/readyz` |
| Integration | Testcontainers (real Postgres 18, Redis 8, RabbitMQ 4) | tenant isolation, idempotency, retries, retention, rate limit concurrency |
| End-to-end | Playwright in Chromium, against the real API and worker | sign up, create a key and workflow, send an event, see the webhook delivered; one company cannot open another's data or the admin dashboard |

Go tests run with the race detector; `go test -short` skips integration tests. The end-to-end tests register fresh companies with unique names, so they run against any database, and run their own webhook receiver.

## 8. CI

GitHub Actions runs on every push to `main` and every pull request:

| Job | Steps |
|---|---|
| Backend | gofmt check, `go vet`, `sqlc diff`, `go test -race`, build |
| Migrations | Goose up, reset, up against a real Postgres 18 service |
| Frontend | `npm ci`, oxlint, typecheck, build |
| End-to-end | Postgres, Redis and RabbitMQ services; migrations; start the API and worker; Playwright tests; server logs and the report on failure |
