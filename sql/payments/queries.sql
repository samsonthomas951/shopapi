-- name: GetPaymentByOrderID :one
SELECT * FROM payments WHERE order_id = $1;

-- name: CreatePayment :one
INSERT INTO payments (order_id, payment_id, amount_cents, status, failure_reason)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;
