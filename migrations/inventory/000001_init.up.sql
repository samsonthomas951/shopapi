CREATE TABLE products (
    id          BIGSERIAL PRIMARY KEY,
    sku         TEXT        NOT NULL UNIQUE,
    name        TEXT        NOT NULL,
    price_cents BIGINT      NOT NULL CHECK (price_cents >= 0),
    stock       INTEGER     NOT NULL CHECK (stock >= 0),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Seed a few products so the system is testable from day one.
INSERT INTO products (sku, name, price_cents, stock) VALUES
  ('SKU-001', 'Wireless Mouse',     2999,  50),
  ('SKU-002', 'Mechanical Keyboard', 9999, 20),
  ('SKU-003', 'USB-C Hub',           4500, 100),
  ('SKU-004', 'Out of Stock Item',   1000,   0);
