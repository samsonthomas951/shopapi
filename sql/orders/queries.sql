-- name: CreateOrder :one
INSERT INTO orders (customer_id, product_id, quantity, total_cents)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetOrder :one
SELECT * FROM orders WHERE id = $1;

-- name: ListOrdersByCustomer :many
SELECT * FROM orders
WHERE customer_id = $1 AND id > $2
ORDER BY id ASC
LIMIT $3;

-- name: ListAllOrders :many
SELECT * FROM orders
WHERE id > $1
ORDER BY id ASC
LIMIT $2;

-- name: UpdateOrderStatus :one
UPDATE orders
SET status     = $2,
    updated_at = NOW()
WHERE id = $1
RETURNING *;
