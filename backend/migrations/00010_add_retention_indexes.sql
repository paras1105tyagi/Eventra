-- +goose Up
CREATE INDEX events_received_at_idx ON events (received_at);
CREATE INDEX outbox_event_id_idx ON outbox (event_id);

-- +goose Down
DROP INDEX outbox_event_id_idx;
DROP INDEX events_received_at_idx;
