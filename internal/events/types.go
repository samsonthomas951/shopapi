// Package events defines the event types published and consumed
// across services. Subject (topic) names are constants here so
// services can't typo them.
package events

import "time"

// Subject names. Format: <domain>.<event>.
const (
	SubjectOrderCreated     = "order.created"
	SubjectPaymentSucceeded = "payment.succeeded"
	SubjectPaymentFailed    = "payment.failed"
)

// Stream names. We use one stream per domain.
const (
	StreamOrders   = "ORDERS"
	StreamPayments = "PAYMENTS"
)

// EventEnvelope is metadata wrapping every event. Producers fill it in;
// consumers read it for tracing and idempotency.
type EventEnvelope struct {
	EventID   string    `json:"event_id"`     // ULID, unique per event instance
	Version   int       `json:"version"`      // schema version of Data
	Source    string    `json:"source"`       // service that published it
	OccurredAt time.Time `json:"occurred_at"` // when the source thinks it happened
}

// OrderCreated is published by the orders service after an order is
// successfully written with status=pending_payment.
type OrderCreated struct {
	EventEnvelope
	OrderID    int64  `json:"order_id"`
	CustomerID string `json:"customer_id"`
	ProductID  int64  `json:"product_id"`
	Quantity   int32  `json:"quantity"`
	TotalCents int64  `json:"total_cents"`
}

// PaymentSucceeded is published by the payments service.
type PaymentSucceeded struct {
	EventEnvelope
	OrderID     int64  `json:"order_id"`
	PaymentID   string `json:"payment_id"`   // UUID from the (mocked) payment processor
	AmountCents int64  `json:"amount_cents"`
}

// PaymentFailed is published by the payments service on failure.
type PaymentFailed struct {
	EventEnvelope
	OrderID     int64  `json:"order_id"`
	Reason      string `json:"reason"`       // e.g. "insufficient_funds"
	AmountCents int64  `json:"amount_cents"` // for compensation: how much was attempted
	ProductID   int64  `json:"product_id"`   // for stock release
	Quantity    int32  `json:"quantity"`     // for stock release
}
