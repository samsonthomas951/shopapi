package inventory

import (
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
)

var (
	reserveTotal metric.Int64Counter
	releaseTotal metric.Int64Counter
)

func InitMetrics() {
	m := otel.Meter("inventory")
	var err error
	reserveTotal, err = m.Int64Counter("inventory_reserve_total",
		metric.WithDescription("Count of Reserve attempts, labelled by result"))
	if err != nil {
		panic(err)
	}
	releaseTotal, err = m.Int64Counter("inventory_release_total",
		metric.WithDescription("Count of Release attempts, labelled by result"))
	if err != nil {
		panic(err)
	}
}
