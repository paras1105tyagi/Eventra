-- +goose Up
CREATE TABLE api_keys (
    id              UUID        PRIMARY KEY DEFAULT uuidv7(),
    organization_id UUID        NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    name            TEXT        NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    prefix          TEXT        NOT NULL,
    key_hash        BYTEA       NOT NULL UNIQUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at      TIMESTAMPTZ
);

CREATE INDEX api_keys_organization_id_idx ON api_keys (organization_id);

-- +goose Down
DROP TABLE api_keys;
