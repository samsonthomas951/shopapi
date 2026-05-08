package orders

import (
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
)

var ordersCreated metric.Int64Counter

// InitMetrics builds the orders service instruments. Call once at
// startup, after the global meter provider is installed.
func InitMetrics() {
	m := otel.Meter("orders")
	var err error
	ordersCreated, err = m.Int64Counter("orders_created_total",
		metric.WithDescription("Count of CreateOrder attempts, labelled by result"))
	if err != nil {
		panic(err)
	}
}
