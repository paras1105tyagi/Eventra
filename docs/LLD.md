# Eventra: low-level design

See [HLD.md](HLD.md) for the big picture, [API.md](API.md) for endpoints and [ARCHITECTURE.md](../ARCHITECTURE.md) for the ER diagram.

## 1. Code structure

```text
backend/
├── cmd/api        wires modules into the HTTP server
├── cmd/worker     outbox publisher, consumer, retry loop, retention
├── cmd/seed       demo data
└── internal/<module>/
    ├── handler.go   HTTP: parse, validate input shape, map errors to status codes
    ├── service.go   rules: validation, transactions, tenant checks
    └── *_test.go
    database/db/     sqlc-generated queries (from queries/*.sql)
```

Rules the code follows:
- **Handlers never touch SQL; services never touch HTTP.**
- **Interfaces are declared by the consumer.** For example, `apikeys.Handler` depends on a small `keyService` interface, so handler tests use a fake.
- **Dependencies are passed in constructors** (`NewService(pool)`); there are no globals except Prometheus metrics.
- **Helpers return values**; they don't fill structs through pointers.
- **SQL is written by hand** and compiled to typed Go by sqlc, so queries are checked at build time.

## 2. Tables, keys and indexes

| Table | Important constraints and indexes | Why |
|---|---|---|
| `events` | `UNIQUE (organization_id, idempotency_key)`; index on `received_at` | Idempotent ingest; fast retention lookups |
| `outbox` | Partial index on unpublished rows; index on `event_id` | Publisher scans only pending rows; fast cascade deletes |
| `workflows` | `active_version_id` points at an immutable `workflow_versions` row | Editing never changes history; rollback is a pointer move |
| `executions` | `UNIQUE (event_id, workflow_id)` | A duplicate queue message can't run a workflow twice |
| `action_runs` | Partial indexes on due pending rows and on running rows' `locked_until` | Fast claiming by the retry loop |
| `action_attempts` | One row per try, with error text | Full history in the UI |

All IDs are UUIDv7: time-ordered, so they work as pagination cursors and keep B-tree inserts at the end of the index.

## 3. State machines

```mermaid
stateDiagram-v2
    [*] --> pending
    pending --> running: claimed
    running --> succeeded: attempt ok
    running --> pending: failed, attempts left
    running --> failed: failed, no attempts left
    failed --> pending: manual retry
    note right of running
        lease expired (worker died):
        reclaimed with the same attempt number
    end note
```

An **execution** is `running` until every action run has finished. It is then `succeeded` if all succeeded, otherwise `failed`. A manual retry sets it back to `running`.

## 4. Core algorithms

### 4.1 Idempotent ingest
```sql
INSERT INTO events (...) VALUES (...)
ON CONFLICT (organization_id, idempotency_key) DO NOTHING
RETURNING id;
```
- **A row came back:** a new event. Insert the outbox row in the same transaction and return 202.
- **No row:** the key was used before. Load that event and compare the stored SHA-256 of (event name + compacted payload) with this request's hash.
  - Same hash: it's a retry of the same request, so return the original event with 200.
  - Different hash: return 409.

The unique constraint, not application code, decides the race between two concurrent requests.

### 4.2 Outbox publisher
Loop every second, or immediately while there's a backlog:
1. Begin a transaction. Select up to 100 unpublished rows with `FOR UPDATE SKIP LOCKED`, so several workers never pick the same rows.
2. Publish each event ID to RabbitMQ and wait for broker confirms.
3. Mark the confirmed rows published, then commit.

A crash between steps 2 and 3 republishes the message. That's safe because of the unique `executions (event_id, workflow_id)` constraint.

### 4.3 Consumer
For each message (10 at a time, prefetch 10, manual ack):
1. Malformed message: dead-letter it.
2. Process the event: find matching workflows, then in one transaction insert executions and action runs with `ON CONFLICT DO NOTHING`.
3. Claim and run actions in chunks of 10, then ack.
4. On a processing error: requeue the first time; if the message was already redelivered, dead-letter it.

### 4.4 Claiming with leases
```sql
WITH due AS (
  SELECT ar.id, ar.status AS previous_status FROM action_runs ar ...
  WHERE (ar.status = 'pending' AND ar.next_attempt_at <= now())
     OR (ar.status = 'running' AND ar.locked_until < now())
  ORDER BY ar.next_attempt_at LIMIT $n
  FOR UPDATE OF ar SKIP LOCKED)
UPDATE action_runs ar SET status = 'running',
  attempts = CASE WHEN due.previous_status = 'running' THEN ar.attempts ELSE ar.attempts + 1 END,
  locked_until = now() + lease
FROM due WHERE ar.id = due.id RETURNING ...;
```
- **Lease:** 2 minutes. Each attempt is capped at 30 seconds, and a worker claims only as many actions as it can run at once (10), so the lease can't expire while an action is waiting for a free slot.
- **Expired lease** (the worker died): the run is reclaimed with the **same** attempt number, so the dead worker's attempt isn't counted twice.

### 4.5 Recording a result
All in one transaction:
1. Lock the execution row: `SELECT ... FOR UPDATE`.
2. Update the action run, but only if its attempt number still matches. A worker that lost its lease can't overwrite the new owner's result.
3. Insert the `action_attempts` row.
4. If nothing is left pending, set the execution's final status.

Locking the execution first means two actions finishing at the same moment can't both conclude "I'm not last".

### 4.6 Backoff
```text
delay(attempt) = 2s × 2^min(attempt-1, 3) × random(0.8 .. 1.2)
```
That gives waits of about 2, 4, 8 and 16 seconds between the 5 attempts. The jitter stops many failed actions from retrying at the same instant.

### 4.7 Token bucket (Redis Lua, atomic)
```text
tokens = min(burst, tokens + elapsed_ms × rate / 1000)
if tokens >= 1: tokens -= 1, allow
else: retry_after = ceil((1 - tokens) / rate)
store tokens + timestamp; expire the key after burst / rate + 1 s
```
- **Clock:** it uses Redis `TIME`, so API servers with skewed clocks agree.
- **Key:** `ratelimit:events:<organization_id>`.
- **Fallback:** the same math in Go, behind a mutex. It's used when Redis errors or takes over 200 ms.

### 4.8 Retention
Every hour (and at start-up):
1. Fix the cutoff once: `now - EVENT_RETENTION_DAYS`.
2. Repeat until a batch deletes fewer than 1,000 rows:
```sql
DELETE FROM events WHERE id IN (
  SELECT id FROM events WHERE received_at < $cutoff ORDER BY received_at LIMIT 1000);
```
3. Delete expired sessions.

Foreign keys with `ON DELETE CASCADE` remove each deleted event's outbox row, executions, action runs and attempts. Each batch commits on its own, so locks are held only briefly.

### 4.9 Dashboard stats
- Time buckets come from `generate_series` + `date_bin`, `LEFT JOIN`ed to the data, so empty minutes show 0 instead of disappearing.
- Counts use `count(*) FILTER (WHERE status = ...)` in one pass.
- One query serves both the company and the admin view: a nullable organization filter (`sqlc.narg`).

## 5. API conventions
- Every error has the same shape: `{"error": {"code", "message"}}`. Internal errors never leak details.
- Lists use cursor pagination by ID (`id < cursor`, newest first). It's stable under inserts, unlike `OFFSET`.
- Another company's resource returns 404, never 403.
- Request bodies: limited to 256 KB, unknown fields rejected, `Content-Type` must be JSON.

## 6. Concurrency summary

| Shared thing | Protected by |
|---|---|
| Duplicate events | Unique `(organization_id, idempotency_key)` |
| Duplicate executions | Unique `(event_id, workflow_id)` |
| Two workers on one outbox row or action run | `FOR UPDATE SKIP LOCKED` |
| A slow worker overwriting a newer result | Attempt-number check on update |
| Two actions finishing together | Lock on the execution row |
| Rate limit counters across API servers | Single Lua script in Redis |

## 7. Testing

| Level | Tool | Examples |
|---|---|---|
| Unit | Go `testing`, table-driven | config parsing, backoff bounds, token bucket math with a fake clock |
| HTTP | `httptest` with fake services | status codes, owner vs member, request validation, metric labels |
| Integration | Testcontainers: real Postgres, Redis, RabbitMQ | tenant isolation, idempotency races, lease expiry, retention cascades, 50 concurrent rate-limit requests letting exactly 10 through |
| End-to-end | Playwright against the real API and worker | sign up → key → workflow → event → webhook received; cross-company access denied |
| Load | k6 | 1,000 events/s, latency thresholds, worker drain time |

CI runs all of it on every push.
