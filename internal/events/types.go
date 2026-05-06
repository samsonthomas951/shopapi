package events

import "time"

const (
	SubjectOrderCreated     = "order.created"
	SubjectPaymentSucceeded = "payment.succeeded"
	SubjectPaymentFailed    = "payment.failed"
)

const (
	StreamOrders   = "ORDERS"
	StreamPayments = "PAYMENTS"
)

// EventEnvelope is metadata wrapping every event.
type EventEnvelope struct {
	EventID    string            `json:"event_id"`
	Version    int               `json:"version"`
	Source     string            `json:"source"`
	OccurredAt time.Time         `json:"occurred_at"`

	// TraceCarrier holds W3C trace context (traceparent, tracestate).
	// Producers inject; consumers extract. Empty for events published
	// outside any active span.
	TraceCarrier map[string]string `json:"trace_carrier,omitempty"`
}

type OrderCreated struct {
	EventEnvelope
	OrderID    int64  `json:"order_id"`
	CustomerID string `json:"customer_id"`
	ProductID  int64  `json:"product_id"`
	Quantity   int32  `json:"quantity"`
	TotalCents int64  `json:"total_cents"`
}

type PaymentSucceeded struct {
	EventEnvelope
	OrderID     int64  `json:"order_id"`
	PaymentID   string `json:"payment_id"`
	AmountCents int64  `json:"amount_cents"`
}

type PaymentFailed struct {
	EventEnvelope
	OrderID     int64  `json:"order_id"`
	Reason      string `json:"reason"`
	AmountCents int64  `json:"amount_cents"`
	ProductID   int64  `json:"product_id"`
	Quantity    int32  `json:"quantity"`
}
