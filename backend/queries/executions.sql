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
INSERT INTO action_runs (execution_id, position, type, config, max_attempts)
VALUES ($1, $2, $3, $4, $5);

-- name: ClaimActionRuns :many
WITH due AS (
    SELECT ar.id, ar.status AS previous_status
    FROM action_runs ar
    JOIN executions e ON e.id = ar.execution_id
    WHERE ((ar.status = 'pending' AND ar.next_attempt_at <= now())
        OR (ar.status = 'running' AND ar.locked_until < now()))
      AND (sqlc.narg('event_id')::uuid IS NULL OR e.event_id = sqlc.narg('event_id'))
    ORDER BY ar.next_attempt_at, ar.id
    LIMIT sqlc.arg('row_limit')
    FOR UPDATE OF ar SKIP LOCKED
),
claimed AS (
    UPDATE action_runs ar
    SET status = 'running',
        attempts = CASE WHEN due.previous_status = 'running' THEN ar.attempts ELSE ar.attempts + 1 END,
        locked_until = now() + make_interval(secs => sqlc.arg('lease_seconds')::float8)
    FROM due
    WHERE ar.id = due.id
    RETURNING ar.id, ar.execution_id, ar.type, ar.config, ar.attempts, ar.max_attempts, due.previous_status
)
SELECT c.id, c.execution_id, c.type, c.config, c.attempts, c.max_attempts, c.previous_status,
       ev.id AS event_id, ev.event_name, ev.payload, ev.received_at
FROM claimed c
JOIN executions e ON e.id = c.execution_id
JOIN events ev ON ev.id = e.event_id;

-- name: RecordAttempt :exec
INSERT INTO action_attempts (action_run_id, attempt, status, error, started_at)
VALUES ($1, $2, $3, $4, $5);

-- name: FinishActionRun :execrows
UPDATE action_runs
SET status = sqlc.arg('status'),
    last_error = sqlc.narg('last_error'),
    locked_until = NULL,
    finished_at = now()
WHERE id = sqlc.arg('id')
  AND status = 'running'
  AND attempts = sqlc.arg('attempt');

-- name: ScheduleRetry :execrows
UPDATE action_runs
SET status = 'pending',
    last_error = sqlc.arg('last_error'),
    locked_until = NULL,
    next_attempt_at = now() + make_interval(secs => sqlc.arg('delay_seconds')::float8)
WHERE id = sqlc.arg('id')
  AND status = 'running'
  AND attempts = sqlc.arg('attempt');

-- name: FinishExecution :exec
UPDATE executions e
SET status = CASE
        WHEN EXISTS (SELECT 1 FROM action_runs ar WHERE ar.execution_id = e.id AND ar.status = 'failed') THEN 'failed'
        ELSE 'succeeded'
    END,
    finished_at = now()
WHERE e.id = $1
  AND e.status = 'running'
  AND NOT EXISTS (SELECT 1 FROM action_runs ar WHERE ar.execution_id = e.id AND ar.status IN ('pending', 'running'));

-- name: LockExecutionForUpdate :exec
SELECT 1
FROM executions
WHERE id = $1
FOR UPDATE;

-- name: LockExecution :one
SELECT status
FROM executions
WHERE organization_id = $1
  AND id = $2
FOR UPDATE;

-- name: ResetFailedActionRuns :execrows
UPDATE action_runs
SET status = 'pending',
    next_attempt_at = now(),
    max_attempts = attempts + sqlc.arg('extra_attempts')::integer,
    finished_at = NULL
WHERE execution_id = sqlc.arg('execution_id')
  AND status = 'failed';

-- name: ReopenExecution :exec
UPDATE executions
SET status = 'running',
    finished_at = NULL
WHERE id = $1;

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
SELECT id, position, type, config, status, attempts, max_attempts, next_attempt_at, last_error, created_at, finished_at
FROM action_runs
WHERE execution_id = $1
ORDER BY position;

-- name: ListActionAttempts :many
SELECT at.action_run_id, at.attempt, at.status, at.error, at.started_at, at.finished_at
FROM action_attempts at
JOIN action_runs ar ON ar.id = at.action_run_id
WHERE ar.execution_id = $1
ORDER BY at.action_run_id, at.attempt;
