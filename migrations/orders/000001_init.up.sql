CREATE TABLE orders (
    id          BIGSERIAL PRIMARY KEY,
    customer_id TEXT        NOT NULL,
    product_id  BIGINT      NOT NULL,
    quantity    INTEGER     NOT NULL CHECK (quantity > 0),
    total_cents BIGINT      NOT NULL CHECK (total_cents >= 0),
    status      TEXT        NOT NULL DEFAULT 'created'
                CHECK (status IN ('created', 'paid', 'cancelled')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_orders_customer_id ON orders(customer_id);
CREATE INDEX idx_orders_created_at ON orders(created_at DESC);
