# Eventra API

Base URL: `http://localhost:8080` locally. All bodies are JSON. Timestamps are RFC 3339 in UTC and IDs are UUIDv7.

## Authentication

| Caller | How | Used for |
|---|---|---|
| Customer backend | `Authorization: Bearer <api key>` | `POST /api/v1/events` only |
| Dashboard user | `eventra_session` cookie from `POST /api/v1/auth/login` (HttpOnly, SameSite=Lax) | everything else |

A user only sees organizations they belong to. Any other organization ID returns **404**, the same as one that does not exist, so IDs cannot be probed. Routes marked **owner** return 403 to members. `/api/v1/admin/*` returns 404 to everyone except platform admins.

## Errors

Every error has the same shape:

```json
{ "error": { "code": "validation_failed", "message": "event_name is required" } }
```

| Status | Codes |
|---|---|
| 400 | `invalid_request` (malformed JSON, unknown fields, bad cursor or filter), `validation_failed` |
| 401 | `unauthenticated`, `invalid_api_key`, `invalid_credentials` |
| 403 | `forbidden` |
| 404 | `not_found` |
| 409 | `email_taken`, `idempotency_conflict`, `not_retryable` |
| 413 | `invalid_request` (body over the limit) |
| 415 | `invalid_request` (`Content-Type` is not `application/json`) |
| 429 | `rate_limited` (with `Retry-After` in seconds) |
| 500 | `internal_error` (details only in server logs) |

## Pagination

List endpoints return newest first, `limit` items (default 50, max 100) and a `next_cursor`. Pass it back as `cursor` for the next page; it is `null` on the last page.

---

## Ingest events

### `POST /api/v1/events`

Headers: `Authorization: Bearer <api key>`, optional `Idempotency-Key` (printable ASCII, up to 255 characters). The body is limited to 256 KB.

```json
{ "event_name": "order.created", "payload": { "order_id": 1001, "total": 499 } }
```

`event_name` matches `^[a-z0-9][a-z0-9._-]{0,99}$`; `payload` must be a JSON object.

| Status | Meaning |
|---|---|
| 202 | Stored and queued for workflows |
| 200 | Same `Idempotency-Key` and same request as an earlier event: the original event is returned, nothing runs again |
| 409 | Same `Idempotency-Key` with a different event name or payload |
| 429 | The organization is over its rate limit; retry after `Retry-After` seconds |

```json
{ "id": "0193f7a1-…", "event_name": "order.created", "idempotency_key": "order-1001", "received_at": "2026-12-15T10:00:00Z" }
```

Every response carries `X-RateLimit-Limit` and `X-RateLimit-Remaining`.

### Webhook deliveries

A webhook action sends `POST` to the configured URL with `Content-Type: application/json`, `User-Agent: Eventra/1.0` and `Eventra-Delivery-Id` (the same ID on every retry of one action, so receivers can de-duplicate):

```json
{ "event_id": "0193f7a1-…", "event_name": "order.created", "payload": { "order_id": 1001 }, "received_at": "2026-12-15T10:00:00Z" }
```

Any 2xx is success. Network errors, no answer within 10 seconds, and 408, 425, 429 or 5xx are retried with exponential backoff, up to 5 attempts. Any other status, including redirects, fails at once. In production, URLs that resolve to a private or internal address are refused and fail at once.

---

## Auth

| Method | Path | Body | Result |
|---|---|---|---|
| POST | `/api/v1/auth/register` | `email`, `password` (8+ characters), `organization_name` | 201 with the user and the new organization; the user is its owner |
| POST | `/api/v1/auth/login` | `email`, `password` | 200 with the user and their organizations; sets the session cookie |
| POST | `/api/v1/auth/logout` | | 204; deletes the session |
| GET | `/api/v1/auth/me` | | 200 with the user (including `is_platform_admin`) and their organizations |

## Organization

All under `/api/v1/orgs/{orgID}` with a session.

| Method | Path | Role | Result |
|---|---|---|---|
| PATCH | `/` | owner | Rename: `{ "name": "Acme Retail" }` |
| GET | `/members` | any | `{ "members": [{ "user_id", "email", "role", "joined_at" }] }` |
| GET | `/stats?range=1h\|24h\|7d` | any | Dashboard totals, a time series, runs by workflow, retry outcomes and top failing actions |

## API keys

| Method | Path | Role | Result |
|---|---|---|---|
| GET | `/api-keys` | any | `{ "api_keys": [{ "id", "name", "prefix", "created_at", "revoked_at" }] }` |
| POST | `/api-keys` | owner | `{ "name": "Production" }` → 201 with `key`, shown only this once; only its SHA-256 hash is stored |
| DELETE | `/api-keys/{keyID}` | owner | 204; the key stops working immediately |

## Events

| Method | Path | Query | Result |
|---|---|---|---|
| GET | `/events` | `event_name`, `limit`, `cursor` | `{ "events": [...], "next_cursor" }`, without payloads |
| GET | `/events/{eventID}` | | One event with its payload |

## Workflows

A workflow has a name, an enabled flag and a list of immutable versions. Each version holds the `event_name` it listens for and 1 to 10 actions that run in parallel:

```json
{
  "name": "Notify warehouse",
  "event_name": "order.created",
  "actions": [
    { "type": "webhook", "config": { "url": "https://example.com/hooks/orders" } },
    { "type": "email", "config": { "to": "ops@example.com", "subject": "New order" } }
  ]
}
```

| Method | Path | Role | Result |
|---|---|---|---|
| GET | `/workflows` | any | All workflows that are not archived, with their active version |
| GET | `/workflows/{workflowID}` | any | One workflow |
| GET | `/workflows/{workflowID}/versions` | any | Every version, newest first |
| POST | `/workflows` | owner | 201; creates version 1 |
| PUT | `/workflows/{workflowID}` | owner | Saves a new version and makes it active |
| PATCH | `/workflows/{workflowID}` | owner | `{ "enabled": false }` pauses it |
| POST | `/workflows/{workflowID}/versions/{version}/activate` | owner | Rolls back to an earlier version |
| DELETE | `/workflows/{workflowID}` | owner | 204; archives it (history is kept) |

## Executions

One execution is one workflow run for one event; it has one action run per action, and each action run keeps its attempt history.

| Method | Path | Query | Result |
|---|---|---|---|
| GET | `/executions` | `status` (`running`, `succeeded`, `failed`), `event_id`, `limit`, `cursor` | `{ "executions": [...], "next_cursor" }` |
| GET | `/executions/{executionID}` | | One execution with `action_runs`, each with `history` of attempts |
| POST | `/executions/{executionID}/retry` | | **owner**. Reopens a failed execution and gives its failed actions 5 more attempts; 409 `not_retryable` otherwise |

## Platform admin

| Method | Path | Result |
|---|---|---|
| GET | `/api/v1/admin/stats?range=1h\|24h\|7d` | Totals across every organization, a time series, and per-organization counts. Aggregates only: no payloads, URLs or workflow names |

## Health and metrics

| Path | Port | Result |
|---|---|---|
| `GET /healthz` | API | 200 while the process is up |
| `GET /readyz` | API | 200 when Postgres answers, 503 otherwise |
| `GET /metrics` | 9464 (API), 9465 (worker) | Prometheus metrics, on internal ports only |
