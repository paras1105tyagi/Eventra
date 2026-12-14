-- +goose Up
ALTER TABLE action_runs DROP CONSTRAINT action_runs_status_check;
ALTER TABLE action_runs ADD CONSTRAINT action_runs_status_check CHECK (status IN ('pending', 'running', 'succeeded', 'failed'));

ALTER TABLE action_runs
    ADD COLUMN max_attempts    INTEGER     NOT NULL DEFAULT 5 CHECK (max_attempts > 0),
    ADD COLUMN next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ADD COLUMN locked_until    TIMESTAMPTZ;

CREATE INDEX action_runs_due_idx ON action_runs (next_attempt_at) WHERE status = 'pending';
CREATE INDEX action_runs_lease_idx ON action_runs (locked_until) WHERE status = 'running';

CREATE TABLE action_attempts (
    id            UUID        PRIMARY KEY DEFAULT uuidv7(),
    action_run_id UUID        NOT NULL REFERENCES action_runs (id) ON DELETE CASCADE,
    attempt       INTEGER     NOT NULL CHECK (attempt > 0),
    status        TEXT        NOT NULL CHECK (status IN ('succeeded', 'failed')),
    error         TEXT,
    started_at    TIMESTAMPTZ NOT NULL,
    finished_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (action_run_id, attempt)
);

-- +goose Down
DROP TABLE action_attempts;

DROP INDEX action_runs_lease_idx;
DROP INDEX action_runs_due_idx;

UPDATE action_runs SET status = 'pending' WHERE status = 'running';

ALTER TABLE action_runs
    DROP COLUMN locked_until,
    DROP COLUMN next_attempt_at,
    DROP COLUMN max_attempts;

ALTER TABLE action_runs DROP CONSTRAINT action_runs_status_check;
ALTER TABLE action_runs ADD CONSTRAINT action_runs_status_check CHECK (status IN ('pending', 'succeeded', 'failed'));
