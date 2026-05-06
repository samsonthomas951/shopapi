# shopapi
 
E-commerce microservices in Go. Now with traces.
 
## Quick start
 
```
make up
make smoke
```
 
- Public API at `http://localhost:8080`
- Jaeger UI at `http://localhost:16686`
- NATS monitoring at `http://localhost:8222`
 
## Architecture
 
```
                            +---------------+
                            |   curl/UI     |
                            +-------+-------+
                                    | HTTP
                            +-------v-------+
                            |   gateway     |  :8080
                            +-------+-------+
                                    | gRPC + JWT + trace_ctx
                            +-------v-------+
              +---publish-->|    orders     |  :9001  → ordersdb
              |             +-------+-------+
              |                     | gRPC + JWT + trace_ctx
              |                     v
              |             +---------------+
              |             |   inventory   |  :9002  → inventorydb
              |             +---------------+
              |
+-------------+-------+      +----------+
|   NATS JetStream    |      |  Jaeger  |  :16686
|  ORDERS, PAYMENTS   |      |  (OTLP)  |  :4318
+----+-----------+----+      +----+-----+
     |           ^                ^
     v           |                | OTLP traces from every service
+---------+    publish             |
| payments| ---/  ------------------'
+---------+    → paymentsdb
```
 
Every span across HTTP, gRPC, NATS, and pgx is exported to Jaeger.
A single `POST /orders` is one trace, end to end.
 
## What's done (Parts 1+2+3)
 
- gRPC contracts, code generation, status code propagation
- Database per service, no cross-DB FKs, atomic stock with CHECK constraints
- Event-driven payments with NATS JetStream, durable consumers, idempotent handlers
- Saga compensation: failed payment → release stock + cancel order
- Inter-service JWT auth via gRPC unary interceptors
- Distributed tracing: HTTP, gRPC, pgx, NATS — all stitched into one trace
- Smoke test that validates the full saga AND that traces hit Jaeger
 
## What's not (still)
 
- Outbox pattern for guaranteed event publication
- Idempotent inventory.Release (so failed compensation retries don't double-credit)
- Authorization (which service is allowed to call which method)
- TLS between services / mTLS
- Real authentication at the gateway (anyone can hit POST /orders)
- Metrics (Prometheus / OTel metrics) and logs-as-traces
- Production sampling — all traces are kept; real prod uses parent-based + tail sampling
- Production deployment (Kubernetes, Helm)
 
## Layout
 
- `cmd/{gateway,orders,inventory,payments}` — service main packages
- `internal/{gateway,orders,inventory,payments}` — service code
- `internal/auth` — JWT + gRPC interceptors
- `internal/events` — event types, NATS bus, trace propagation across NATS
- `internal/dbpool` — pgx pool with otelpgx wired in
- `internal/telemetry` — OTel SDK setup
- `internal/pb/...` — generated gRPC code
- `proto/` — service contracts
- `migrations/{orders,inventory,payments}` — golang-migrate files
- `sql/{orders,inventory,payments}/queries.sql` — sqlc input
- `scripts/smoke.sh` — full saga + trace verification end-to-end
 
## Tracing tips
 
1. Open Jaeger at http://localhost:16686 → Service: `gateway` → Find Traces.
2. Click any trace to see the flame graph across all services.
3. Search by `tags: order.id=N` to find every span for a given order.
4. Click any span → Tags pane shows DB query text, gRPC method, NATS subject.
5. Span events (the small markers on the timeline) capture interesting branches like `already_paid_skipped` and `concurrent_duplicate`.
 
## Next directions (not in tutorials)
 
- **Outbox pattern.** Add an `outbox` table per service that holds events waiting to publish. Write to it inside the same transaction as the domain change. A separate goroutine drains it. Solves "wrote DB but failed to publish" forever.
- **Metrics.** OTel SDK supports metrics too. Wire `otlpmetricgrpc` and add per-handler counters/histograms. Jaeger doesn't display metrics, but a single Otel Collector → Prometheus + Jaeger is a common setup.
- **mTLS.** Replace `insecure.NewCredentials()` with `credentials.NewTLS(...)`. Each service gets a cert. Real prod runs cert-manager or SPIFFE.
- **Tail sampling.** Replace `AlwaysSample` with a setup where you keep all error traces and sample 1% of successful ones. Implemented in the OTel Collector, not the SDK.
