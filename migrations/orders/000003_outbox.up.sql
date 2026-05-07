CREATE TABLE outbox (
    id            BIGSERIAL PRIMARY KEY,
    subject       TEXT        NOT NULL,
    payload       BYTEA       NOT NULL,
    trace_carrier JSONB       NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    published_at  TIMESTAMPTZ,
    attempts      INTEGER     NOT NULL DEFAULT 0,
    last_error    TEXT
);

CREATE INDEX idx_outbox_unpublished ON outbox (id) WHERE published_at IS NULL;
