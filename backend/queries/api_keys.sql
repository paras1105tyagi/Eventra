-- name: CreateAPIKey :one
INSERT INTO api_keys (organization_id, name, prefix, key_hash)
VALUES ($1, $2, $3, $4)
RETURNING id, name, prefix, created_at;

-- name: ListAPIKeys :many
SELECT id, name, prefix, created_at, revoked_at
FROM api_keys
WHERE organization_id = $1
ORDER BY created_at DESC, id DESC;

-- name: RevokeAPIKey :execrows
UPDATE api_keys
SET revoked_at = COALESCE(revoked_at, now())
WHERE id = $1
  AND organization_id = $2;

-- name: GetActiveAPIKeyByHash :one
SELECT id, organization_id
FROM api_keys
WHERE key_hash = $1
  AND revoked_at IS NULL;
