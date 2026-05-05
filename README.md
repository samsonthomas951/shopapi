# shopapi
 
E-commerce microservices in Go. Now with events.
 
## Quick start
 
```
make up
make smoke
```
 
Public API at `http://localhost:8080`. NATS monitoring at `http://localhost:8222`.
 
## Architecture
 
```
                            +---------------+
                            |   curl/UI     |
                            +-------+-------+
                                    | HTTP
                            +-------v-------+
                            |   gateway     |  :8080
                            +-------+-------+
                                    | gRPC + JWT
                            +-------v-------+
              +---publish-->|    orders     |  :9001  → ordersdb
              |             +-------+-------+
              |                     | gRPC + JWT
              |                     v
              |             +---------------+
              |             |   inventory   |  :9002  → inventorydb
              |             +---------------+
              |
+-------------+-------+
|   NATS JetStream    |
|  ORDERS, PAYMENTS   |
+----+-----------+----+
     |           ^
     v           |
+---------+    publish
| payments| ---/         → paymentsdb
+---------+
```
 
Sync calls: HTTP → gRPC → gRPC, all signed with HS256 JWTs.
Async events: orders publishes `order.created`; payments consumes it,
publishes `payment.{succeeded,failed}`; orders consumes those and
updates the order or compensates by releasing stock.
 
## What's done (Parts 1 + 2)
 
- gRPC contracts + code generation, proper status code propagation
- Database per service, no shared tables, no cross-DB foreign keys
- Atomic stock reservation via DB CHECK constraint
- Event-driven payment processing with NATS JetStream
- Saga compensation: failed payment → release stock + cancel order
- Idempotent event handlers (UNIQUE constraints + status checks)
- Retrying subscribers that wait for not-yet-existing streams
- Inter-service JWT auth via gRPC unary interceptors
 
## What's not (yet)
 
- Distributed tracing — Part 3
- TLS between services (the JWT signs payload integrity, but the
  channel is plaintext; a sniffer on the wire can replay tokens
  within their 5-minute lifetime)
- Authorization (which service can call which method)
- Outbox pattern for guaranteed event publication
- Idempotent inventory.Release (so compensation retries don't
  double-credit stock — see comment in subscriber.go)
- Observability stack (Prometheus, Grafana, Loki)
- Real authentication at the gateway (anyone can hit POST /orders)
 
## Layout
 
- `cmd/{gateway,orders,inventory,payments}` — service main packages
- `internal/{gateway,orders,inventory,payments}` — service code
- `internal/auth` — JWT helpers and gRPC interceptors
- `internal/events` — event types, subjects, NATS bus helper
- `internal/dbpool` — shared pgx pool factory
- `internal/pb/...` — generated gRPC code
- `proto/` — service contracts
- `migrations/{orders,inventory,payments}` — golang-migrate files
- `sql/{orders,inventory,payments}/queries.sql` — sqlc input
- `scripts/smoke.sh` — full saga end-to-end test
