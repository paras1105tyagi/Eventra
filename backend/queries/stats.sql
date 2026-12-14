-- name: ExecutionSeries :many
WITH buckets AS (
    SELECT generate_series(
        date_bin(make_interval(secs => sqlc.arg('step_seconds')::float8), now() - make_interval(secs => sqlc.arg('range_seconds')::float8), TIMESTAMPTZ '2000-01-01'),
        now(),
        make_interval(secs => sqlc.arg('step_seconds')::float8)
    ) AS bucket_start
)
SELECT b.bucket_start::timestamptz AS bucket_start,
       count(e.id) FILTER (WHERE e.status = 'succeeded') AS succeeded,
       count(e.id) FILTER (WHERE e.status = 'failed') AS failed,
       count(e.id) FILTER (WHERE e.status = 'running') AS running
FROM buckets b
LEFT JOIN executions e
    ON date_bin(make_interval(secs => sqlc.arg('step_seconds')::float8), e.created_at, TIMESTAMPTZ '2000-01-01') = b.bucket_start
   AND e.created_at >= now() - make_interval(secs => sqlc.arg('range_seconds')::float8)
   AND (sqlc.narg('organization_id')::uuid IS NULL OR e.organization_id = sqlc.narg('organization_id'))
GROUP BY b.bucket_start
ORDER BY b.bucket_start;

-- name: ExecutionTotals :one
SELECT count(*) AS total,
       count(*) FILTER (WHERE status = 'succeeded') AS succeeded,
       count(*) FILTER (WHERE status = 'failed') AS failed,
       count(*) FILTER (WHERE status = 'running') AS running
FROM executions
WHERE created_at >= now() - make_interval(secs => sqlc.arg('range_seconds')::float8)
  AND (sqlc.narg('organization_id')::uuid IS NULL OR organization_id = sqlc.narg('organization_id'));

-- name: EventCount :one
SELECT count(*)
FROM events
WHERE received_at >= now() - make_interval(secs => sqlc.arg('range_seconds')::float8)
  AND (sqlc.narg('organization_id')::uuid IS NULL OR organization_id = sqlc.narg('organization_id'));

-- name: ActionTotals :one
SELECT count(*) FILTER (WHERE ar.status = 'succeeded' AND ar.attempts = 1) AS first_try,
       count(*) FILTER (WHERE ar.status = 'succeeded' AND ar.attempts > 1) AS recovered,
       count(*) FILTER (WHERE ar.status = 'failed') AS failed,
       count(*) FILTER (WHERE ar.status IN ('pending', 'running')) AS in_progress
FROM action_runs ar
JOIN executions e ON e.id = ar.execution_id
WHERE e.created_at >= now() - make_interval(secs => sqlc.arg('range_seconds')::float8)
  AND (sqlc.narg('organization_id')::uuid IS NULL OR e.organization_id = sqlc.narg('organization_id'));

-- name: WorkflowStats :many
SELECT w.id, w.name,
       count(e.id) AS total,
       count(e.id) FILTER (WHERE e.status = 'succeeded') AS succeeded,
       count(e.id) FILTER (WHERE e.status = 'failed') AS failed
FROM executions e
JOIN workflows w ON w.id = e.workflow_id
WHERE e.organization_id = sqlc.arg('organization_id')
  AND e.created_at >= now() - make_interval(secs => sqlc.arg('range_seconds')::float8)
GROUP BY w.id, w.name
ORDER BY total DESC, w.name
LIMIT 10;

-- name: FailingActions :many
SELECT ar.type,
       COALESCE(ar.config->>'url', ar.config->>'to', '')::text AS target,
       count(*) AS failures,
       COALESCE((array_agg(ar.last_error ORDER BY ar.finished_at DESC NULLS LAST))[1], '')::text AS last_error
FROM action_runs ar
JOIN executions e ON e.id = ar.execution_id
WHERE e.organization_id = sqlc.arg('organization_id')
  AND ar.status = 'failed'
  AND e.created_at >= now() - make_interval(secs => sqlc.arg('range_seconds')::float8)
GROUP BY ar.type, target
ORDER BY failures DESC, target
LIMIT 5;

-- name: OrganizationStats :many
SELECT o.id, o.name, o.created_at,
       (SELECT count(*) FROM organization_members m WHERE m.organization_id = o.id) AS members,
       (SELECT count(*) FROM events ev WHERE ev.organization_id = o.id
          AND ev.received_at >= now() - make_interval(secs => sqlc.arg('range_seconds')::float8)) AS events,
       count(e.id) AS executions,
       count(e.id) FILTER (WHERE e.status = 'succeeded') AS succeeded,
       count(e.id) FILTER (WHERE e.status = 'failed') AS failed,
       count(e.id) FILTER (WHERE e.status = 'running') AS running,
       latest.last_event_at
FROM organizations o
LEFT JOIN (
    SELECT organization_id, max(received_at) AS last_event_at
    FROM events
    GROUP BY organization_id
) latest ON latest.organization_id = o.id
LEFT JOIN executions e
    ON e.organization_id = o.id
   AND e.created_at >= now() - make_interval(secs => sqlc.arg('range_seconds')::float8)
GROUP BY o.id, o.name, o.created_at, latest.last_event_at
ORDER BY executions DESC, o.name;
