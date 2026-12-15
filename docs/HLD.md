# Eventra: high-level design

## 1. Problem

Companies want to react to things that happen in their own systems ("an order was created", "a payment failed") without building the plumbing themselves: storing events, calling other systems, retrying when those systems are down, and seeing what happened.

Eventra is that plumbing. A company sends events to one HTTP endpoint. It configures workflows such as "when `order.created` arrives, call our warehouse webhook and email ops". Eventra runs them reliably and shows the history in a dashboard.

## 2. Requirements

### Functional
- Companies sign up; users belong to one or more companies as owner or member.
- Owners create API keys; backends send events with a key.
- Owners create workflows: an event name plus up to 10 actions (webhook or email). Every edit creates a new version; old versions can be restored.
- Each matching event runs the workflow's actions, retrying failures.
- Users see events, runs, every attempt and its error, and charts; owners can retry a failed run.
- A platform admin (the Eventra operator) sees aggregate health across all companies.

### Non-functional
| Requirement | Target |
|---|---|
| Durability | An event that got a 2xx response is never lost |
| Delivery | Every action runs at least once; receivers can de-duplicate by delivery ID |
| Isolation | A company can never read or affect another company's data |
| Ingest latency | Single-digit milliseconds at p95, independent of how slow customer webhooks are |
| Bursts | A traffic spike is queued, not rejected, up to a per-company rate limit |
| Operability | Metrics for every stage; old data cleaned automatically |

## 3. Scale estimates

Measured on one laptop, everything on the same machine:
- Ingest handled 1,000 events/s with p95 8 ms and no errors.
- One worker process delivered about 600 webhooks/s.

Storage: one event with its outbox row, execution, action runs and attempts is about 2–3 KB. Retention keeps 7 days. So 1 event/s ≈ 86k events/day ≈ 250 MB/day ≈ 1.7 GB steady state. The demo rate (one event every 30 s) levels off at a few tens of MB.

## 4. Architecture

```mermaid
flowchart LR
    backend([Company backend]) -->|POST /events + API key| api
    browser([Dashboard]) -->|session cookie| api
    api[API service] --> redis[(Redis<br/>rate limits)]
    api -->|event + outbox row<br/>one transaction| pg[(PostgreSQL)]
    worker[Worker service] -->|read outbox| pg
    worker -->|publish| mq[[RabbitMQ]]
    mq -->|consume| worker
    worker -->|runs, attempts| pg
    worker --> targets([Webhooks / SMTP])
    prom[Prometheus] -.->|scrape| api
    prom -.->|scrape| worker
    prom --> grafana[Grafana]
```

The code is a **modular monolith**: one Go codebase with a package per module (auth, apikeys, events, workflows, executions, stats, ratelimit, retention). It runs as two processes:

| Process | Job | Scales by |
|---|---|---|
| API | Authentication, ingest, dashboard reads and writes | More instances behind a load balancer (stateless; sessions and limits live in Postgres and Redis) |
| Worker | Outbox publisher, queue consumer, retry loop, retention | More instances; work is split with row locks and queue prefetch |

Why not microservices: one team and one database. Splitting would add network calls, deployments and distributed failure modes without a scaling need. The module boundaries still allow extracting one later.

## 5. Main flows

### Ingest
1. Check the API key (SHA-256 lookup) to find the company.
2. Check the company's token bucket in Redis; over the limit means 429.
3. In one transaction, insert the event and an outbox row. An `Idempotency-Key` that was already used returns the original event instead.
4. Return 202. Nothing slow happens on this path.

### Processing
```mermaid
sequenceDiagram
    participant P as Outbox publisher
    participant DB as PostgreSQL
    participant Q as RabbitMQ
    participant C as Consumer
    participant T as Webhook target
    P->>DB: lock unpublished outbox rows (SKIP LOCKED)
    P->>Q: publish event IDs, wait for confirms
    P->>DB: mark published, commit
    Q->>C: deliver event ID
    C->>DB: find matching workflows, create executions + action runs
    C->>DB: claim action runs (lease)
    C->>T: run actions in parallel
    C->>DB: record attempt (success, retry later, or failed)
    C->>Q: ack
```

### Retries
A retry loop runs every second in the worker. It claims action runs whose retry time has come, or whose lease expired because a worker died, and runs them again. Backoff is 2, 4, 8, then 16 seconds with ±20% jitter, for up to 5 attempts.

## 6. Key decisions

| Decision | Why | Alternative considered |
|---|---|---|
| PostgreSQL as the source of truth | Transactions across event, outbox and runs; strong constraints for idempotency and tenancy | NoSQL: loses multi-row transactions |
| Transactional outbox | Writing to the DB and the queue separately can lose events if the process dies in between | Publishing directly from the API |
| RabbitMQ | Per-message ack, redelivery and dead-lettering fit a job queue; simple to run | Kafka: built for replayable logs and huge throughput; more to operate than this needs |
| At-least-once with idempotency | Exactly-once across HTTP is impossible; make duplicates harmless instead | — |
| Row leases with `FOR UPDATE SKIP LOCKED` | Many workers can claim work from one table without blocking each other | Distributed locks in Redis |
| Redis token bucket via a Lua script | Atomic across many API instances; uses Redis time so server clocks don't matter | Per-instance limits only (used as the fallback) |
| 404 for other companies' IDs | Doesn't reveal that an ID exists | 403 |

## 7. Reliability

| Failure | What happens |
|---|---|
| RabbitMQ down | Events still accepted (outbox fills); published when it recovers |
| Worker crashes mid-action | Lease expires after 2 minutes; the retry loop runs the action again with the same delivery ID |
| Publisher crashes after publish, before marking | Message published twice; execution creation is unique per (event, workflow), so nothing runs twice |
| A message keeps failing | Requeued once, then sent to the dead-letter queue |
| Redis down | Rate limiting falls back to in-memory buckets per API instance |
| Customer webhook down | Retries with backoff; after 5 failures the run is failed and can be retried manually |
| Database grows | Hourly retention deletes events older than 7 days; deletes cascade to everything they produced |

## 8. Security and multi-tenancy
- Every company-owned table has `organization_id`; every query filters by it. Company comes from the API key or the session membership, never from the request body.
- Passwords are hashed with argon2id; API keys and session tokens are stored only as SHA-256 hashes.
- Session cookies are HttpOnly and SameSite=Lax (Secure in production).
- Platform admin is a database-only flag; admin endpoints return 404 to everyone else and expose aggregates only.
- Metrics are served on internal ports, not the public API.
- In production, webhooks to private or internal addresses are refused when connecting (SSRF protection).
- Password hashing is capped to a few at a time, so a login flood slows logins instead of exhausting memory.

## 9. Scaling further
1. More API and worker instances: no code changes needed.
2. Postgres becomes the limit first: partition `events` and related tables by time (retention then becomes dropping a partition), add a read replica for dashboard stats, and pre-aggregate stats instead of counting live rows.
3. Very high ingest: batch outbox inserts, or move to Kafka with partitions per company.
4. Noisy tenants: separate queues or weighted fair scheduling per company.

## 10. Known limitations
- Stats queries count live rows; fine at demo scale, not at millions of events per day.
- If the worker is killed while processing, the requeued message counts as "redelivered", so one more failure sends it straight to the dead-letter queue.
- Login and sign-up have no per-IP rate limit.
- No tracing; logs carry request IDs instead.
