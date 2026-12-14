-- name: ClaimOutbox :many
SELECT id, event_id
FROM outbox
WHERE published_at IS NULL
ORDER BY id
LIMIT $1
FOR UPDATE SKIP LOCKED;

-- name: MarkOutboxPublished :exec
UPDATE outbox
SET published_at = now()
WHERE id = ANY(sqlc.arg('ids')::uuid[]);
