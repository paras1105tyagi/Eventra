-- name: DeleteOldEvents :execrows
DELETE FROM events
WHERE id IN (
    SELECT old.id
    FROM events old
    WHERE old.received_at < sqlc.arg('cutoff')
    ORDER BY old.received_at
    LIMIT sqlc.arg('batch_size')
);

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions
WHERE expires_at < now();
