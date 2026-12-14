-- +goose Up
CREATE TABLE executions (
    id                  UUID        PRIMARY KEY DEFAULT uuidv7(),
    organization_id     UUID        NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    event_id            UUID        NOT NULL REFERENCES events (id) ON DELETE CASCADE,
    workflow_id         UUID        NOT NULL REFERENCES workflows (id) ON DELETE CASCADE,
    workflow_version_id UUID        NOT NULL REFERENCES workflow_versions (id) ON DELETE CASCADE,
    status              TEXT        NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'succeeded', 'failed')),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at         TIMESTAMPTZ,
    UNIQUE (event_id, workflow_id)
);

CREATE INDEX executions_organization_id_id_idx ON executions (organization_id, id DESC);

CREATE TABLE action_runs (
    id           UUID        PRIMARY KEY DEFAULT uuidv7(),
    execution_id UUID        NOT NULL REFERENCES executions (id) ON DELETE CASCADE,
    position     INTEGER     NOT NULL CHECK (position >= 0),
    type         TEXT        NOT NULL,
    config       JSONB       NOT NULL,
    status       TEXT        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'succeeded', 'failed')),
    attempts     INTEGER     NOT NULL DEFAULT 0,
    last_error   TEXT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at  TIMESTAMPTZ,
    UNIQUE (execution_id, position)
);

-- +goose Down
DROP TABLE action_runs;
DROP TABLE executions;
