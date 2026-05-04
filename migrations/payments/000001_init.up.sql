CREATE TABLE payments (
    id             BIGSERIAL   PRIMARY KEY,
    order_id       BIGINT      NOT NULL UNIQUE,
    payment_id     TEXT        NOT NULL,
    amount_cents   BIGINT      NOT NULL CHECK (amount_cents >= 0),
    status         TEXT        NOT NULL CHECK (status IN ('succeeded', 'failed')),
    failure_reason TEXT        NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_payments_order_id ON payments(order_id);
