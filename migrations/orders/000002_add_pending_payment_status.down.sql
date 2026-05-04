ALTER TABLE orders ALTER COLUMN status SET DEFAULT 'created';
ALTER TABLE orders DROP CONSTRAINT orders_status_check;
ALTER TABLE orders ADD CONSTRAINT orders_status_check
    CHECK (status IN ('created', 'paid', 'cancelled'));
