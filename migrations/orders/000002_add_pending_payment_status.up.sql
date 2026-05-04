-- Drop the old CHECK constraint and create a new one that includes
-- 'pending_payment'. We have to drop-and-recreate because Postgres
-- doesn't have ALTER CONSTRAINT for CHECK.
ALTER TABLE orders DROP CONSTRAINT orders_status_check;
ALTER TABLE orders ADD CONSTRAINT orders_status_check
    CHECK (status IN ('pending_payment', 'created', 'paid', 'cancelled'));

-- Make 'pending_payment' the new default.
ALTER TABLE orders ALTER COLUMN status SET DEFAULT 'pending_payment';
