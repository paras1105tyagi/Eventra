-- name: CreateWorkflow :one
INSERT INTO workflows (organization_id, name)
VALUES ($1, $2)
RETURNING id;

-- name: CreateWorkflowVersion :one
INSERT INTO workflow_versions (workflow_id, version, event_name, actions, created_by)
VALUES ($1, $2, $3, $4, $5)
RETURNING id;

-- name: SetActiveVersion :exec
UPDATE workflows
SET active_version_id = $2,
    updated_at = now()
WHERE id = $1;

-- name: SetWorkflowName :exec
UPDATE workflows
SET name = $2,
    updated_at = now()
WHERE id = $1;

-- name: LockWorkflow :one
SELECT id
FROM workflows
WHERE organization_id = $1
  AND id = $2
  AND archived_at IS NULL
FOR UPDATE;

-- name: NextWorkflowVersion :one
SELECT (COALESCE(MAX(version), 0) + 1)::int AS next_version
FROM workflow_versions
WHERE workflow_id = $1;

-- name: GetWorkflowVersionID :one
SELECT id
FROM workflow_versions
WHERE workflow_id = $1
  AND version = $2;

-- name: GetWorkflow :one
SELECT w.id, w.name, w.enabled, w.created_at, w.updated_at,
       v.id AS version_id, v.version, v.event_name, v.actions,
       v.created_by AS version_created_by, v.created_at AS version_created_at
FROM workflows w
JOIN workflow_versions v ON v.id = w.active_version_id
WHERE w.organization_id = $1
  AND w.id = $2
  AND w.archived_at IS NULL;

-- name: ListWorkflows :many
SELECT w.id, w.name, w.enabled, w.created_at, w.updated_at,
       v.id AS version_id, v.version, v.event_name, v.actions,
       v.created_by AS version_created_by, v.created_at AS version_created_at
FROM workflows w
JOIN workflow_versions v ON v.id = w.active_version_id
WHERE w.organization_id = $1
  AND w.archived_at IS NULL
ORDER BY w.created_at DESC, w.id DESC;

-- name: ListWorkflowVersions :many
SELECT id, version, event_name, actions, created_by, created_at
FROM workflow_versions
WHERE workflow_id = $1
ORDER BY version DESC;

-- name: SetWorkflowEnabled :execrows
UPDATE workflows
SET enabled = $3,
    updated_at = now()
WHERE organization_id = $1
  AND id = $2
  AND archived_at IS NULL;

-- name: ArchiveWorkflow :execrows
UPDATE workflows
SET archived_at = now(),
    enabled = false,
    updated_at = now()
WHERE organization_id = $1
  AND id = $2
  AND archived_at IS NULL;
