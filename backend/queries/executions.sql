-- name: GetEventForProcessing :one
SELECT id, organization_id, event_name, payload, received_at
FROM events
WHERE id = $1;

-- name: MatchWorkflows :many
SELECT w.id AS workflow_id, v.id AS version_id, v.actions
FROM workflows w
JOIN workflow_versions v ON v.id = w.active_version_id
WHERE w.organization_id = $1
  AND w.enabled
  AND w.archived_at IS NULL
  AND v.event_name = $2
ORDER BY w.id;

-- name: CreateExecution :one
INSERT INTO executions (organization_id, event_id, workflow_id, workflow_version_id)
VALUES ($1, $2, $3, $4)
ON CONFLICT (event_id, workflow_id) DO NOTHING
RETURNING id;

-- name: CreateActionRun :exec
INSERT INTO action_runs (execution_id, position, type, config)
VALUES ($1, $2, $3, $4);

-- name: ListPendingActionRuns :many
SELECT ar.id, ar.type, ar.config
FROM action_runs ar
JOIN executions e ON e.id = ar.execution_id
WHERE e.event_id = $1
  AND ar.status = 'pending'
ORDER BY ar.execution_id, ar.position;

-- name: CompleteActionRun :exec
UPDATE action_runs
SET status = $2,
    attempts = attempts + 1,
    last_error = $3,
    finished_at = now()
WHERE id = $1
  AND status = 'pending';

-- name: FinishExecutions :exec
UPDATE executions e
SET status = CASE
        WHEN EXISTS (SELECT 1 FROM action_runs ar WHERE ar.execution_id = e.id AND ar.status = 'failed') THEN 'failed'
        ELSE 'succeeded'
    END,
    finished_at = now()
WHERE e.event_id = $1
  AND e.status = 'running'
  AND NOT EXISTS (SELECT 1 FROM action_runs ar WHERE ar.execution_id = e.id AND ar.status = 'pending');

-- name: ListExecutions :many
SELECT e.id, e.event_id, ev.event_name, e.workflow_id, w.name AS workflow_name,
       v.version AS workflow_version, e.status, e.created_at, e.finished_at
FROM executions e
JOIN events ev ON ev.id = e.event_id
JOIN workflows w ON w.id = e.workflow_id
JOIN workflow_versions v ON v.id = e.workflow_version_id
WHERE e.organization_id = sqlc.arg('organization_id')
  AND (sqlc.narg('status')::text IS NULL OR e.status = sqlc.narg('status'))
  AND (sqlc.narg('event_id')::uuid IS NULL OR e.event_id = sqlc.narg('event_id'))
  AND (sqlc.narg('before')::uuid IS NULL OR e.id < sqlc.narg('before'))
ORDER BY e.id DESC
LIMIT sqlc.arg('row_limit');

-- name: GetExecution :one
SELECT e.id, e.event_id, ev.event_name, e.workflow_id, w.name AS workflow_name,
       v.version AS workflow_version, e.status, e.created_at, e.finished_at
FROM executions e
JOIN events ev ON ev.id = e.event_id
JOIN workflows w ON w.id = e.workflow_id
JOIN workflow_versions v ON v.id = e.workflow_version_id
WHERE e.organization_id = $1
  AND e.id = $2;

-- name: ListActionRuns :many
SELECT id, position, type, config, status, attempts, last_error, created_at, finished_at
FROM action_runs
WHERE execution_id = $1
ORDER BY position;
