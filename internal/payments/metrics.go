package payments

import (
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
)

var paymentsTotal metric.Int64Counter

func InitMetrics() {
	m := otel.Meter("payments")
	var err error
	paymentsTotal, err = m.Int64Counter("payments_total",
		metric.WithDescription("Count of payment processing outcomes"))
	if err != nil {
		panic(err)
	}
}
