-- +goose Up
CREATE TABLE workflows (
    id                UUID        PRIMARY KEY DEFAULT uuidv7(),
    organization_id   UUID        NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    name              TEXT        NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    enabled           BOOLEAN     NOT NULL DEFAULT true,
    active_version_id UUID,
    archived_at       TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX workflows_organization_id_idx ON workflows (organization_id);

CREATE TABLE workflow_versions (
    id          UUID        PRIMARY KEY DEFAULT uuidv7(),
    workflow_id UUID        NOT NULL REFERENCES workflows (id) ON DELETE CASCADE,
    version     INTEGER     NOT NULL CHECK (version >= 1),
    event_name  TEXT        NOT NULL CHECK (length(event_name) BETWEEN 1 AND 100),
    actions     JSONB       NOT NULL,
    created_by  UUID        REFERENCES users (id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (workflow_id, version),
    UNIQUE (workflow_id, id)
);

ALTER TABLE workflows
    ADD CONSTRAINT workflows_active_version_fkey
    FOREIGN KEY (id, active_version_id) REFERENCES workflow_versions (workflow_id, id);

-- +goose Down
DROP TABLE workflow_versions, workflows;
