-- name: GetProduct :one
SELECT * FROM products WHERE id = $1;

-- name: ListProducts :many
SELECT * FROM products ORDER BY id ASC;

-- name: ReserveStock :one
-- Atomically decrements stock. The CHECK constraint on the table
-- means this UPDATE will fail (returning 0 rows) if the result
-- would be negative.
UPDATE products
SET stock = stock - $2,
    updated_at = NOW()
WHERE id = $1 AND stock >= $2
RETURNING stock;

-- name: ReleaseStock :one
-- Atomically increments stock. Used for saga compensation.
UPDATE products
SET stock = stock + $2,
    updated_at = NOW()
WHERE id = $1
RETURNING stock;
