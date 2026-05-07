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

-- name: MarkReleaseProcessed :execrows
-- Records a processed release. Returns 1 on the first call for a given
-- release_id and 0 on every subsequent call. Callers branch on the row
-- count to decide whether to actually credit stock.
INSERT INTO processed_releases (release_id, product_id, quantity)
VALUES ($1, $2, $3)
ON CONFLICT (release_id) DO NOTHING;
