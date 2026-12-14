-- +goose Up
CREATE TABLE events (
    id              UUID        PRIMARY KEY DEFAULT uuidv7(),
    organization_id UUID        NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    api_key_id      UUID        REFERENCES api_keys (id) ON DELETE SET NULL,
    event_name      TEXT        NOT NULL CHECK (length(event_name) BETWEEN 1 AND 100),
    payload         JSONB       NOT NULL,
    idempotency_key TEXT        CHECK (length(idempotency_key) BETWEEN 1 AND 255),
    request_hash    BYTEA       NOT NULL,
    received_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (organization_id, idempotency_key)
);

CREATE INDEX events_organization_id_id_idx ON events (organization_id, id DESC);
CREATE INDEX events_organization_id_event_name_id_idx ON events (organization_id, event_name, id DESC);

CREATE TABLE outbox (
    id           UUID        PRIMARY KEY DEFAULT uuidv7(),
    event_id     UUID        NOT NULL REFERENCES events (id) ON DELETE CASCADE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at TIMESTAMPTZ
);

CREATE INDEX outbox_unpublished_idx ON outbox (id) WHERE published_at IS NULL;

-- +goose Down
DROP TABLE outbox;
DROP TABLE events;
