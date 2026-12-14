-- name: InsertEvent :one
INSERT INTO events (organization_id, api_key_id, event_name, payload, idempotency_key, request_hash)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (organization_id, idempotency_key) DO NOTHING
RETURNING id, event_name, received_at;

-- name: GetEventByIdempotencyKey :one
SELECT id, event_name, request_hash, received_at
FROM events
WHERE organization_id = $1
  AND idempotency_key = $2;

-- name: InsertOutbox :exec
INSERT INTO outbox (event_id)
VALUES ($1);

-- name: ListEvents :many
SELECT id, event_name, idempotency_key, received_at
FROM events
WHERE organization_id = sqlc.arg('organization_id')
  AND (sqlc.narg('event_name')::text IS NULL OR event_name = sqlc.narg('event_name'))
  AND (sqlc.narg('before')::uuid IS NULL OR id < sqlc.narg('before'))
ORDER BY id DESC
LIMIT sqlc.arg('row_limit');

-- name: GetEvent :one
SELECT id, event_name, payload, idempotency_key, received_at
FROM events
WHERE organization_id = $1
  AND id = $2;
