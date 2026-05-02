# shopapi
 
E-commerce microservices in Go. Three services (gateway, orders, inventory)
behind one HTTP gateway, talking to each other over gRPC, each with its
own Postgres database.
 
## Quick start
 
```
make up
make smoke
```
 
The public API is at `http://localhost:8080`. See `scripts/smoke.sh` for usage.
 
## Architecture
 
```
                +---------------+
                |   curl/ui     |
                +-------+-------+
                        | HTTP
                +-------v-------+
                |   gateway     |  :8080
                +-------+-------+
                        | gRPC
                +-------v-------+
                |    orders     |  :9001  → ordersdb (:5433)
                +-------+-------+
                        | gRPC
                +-------v-------+
                |   inventory   |  :9002  → inventorydb (:5434)
                +---------------+
```
 
## Layout
 
- `cmd/gateway`, `cmd/orders`, `cmd/inventory` — service main packages
- `internal/gateway`, `internal/orders`, `internal/inventory` — service code
- `internal/pb/...` — generated gRPC code (regenerate with `make proto`)
- `internal/dbpool` — shared pgx pool factory
- `proto/` — service contracts (one .proto per service)
- `migrations/{orders,inventory}` — golang-migrate files, per service
- `sql/{orders,inventory}/queries.sql` — sqlc input
- `scripts/smoke.sh` — end-to-end test
 
## What's done (Part 1)
 
- gRPC contracts, code generation, server reflection
- Synchronous gateway → orders → inventory flow
- Atomic stock decrement with database CHECK constraint
- gRPC status code → HTTP status code translation
- Multi-stage builds, distroless runtime, full compose stack
 
## What's not (yet)
 
- TLS between services, inter-service auth (Part 2)
- Async events (NATS JetStream), payment service, saga compensation (Part 2)
- OpenTelemetry tracing across services (Part 3)
- Per-service metrics, retries, circuit breakers
- Real authentication/authorization at the gateway
- Production deployment (Kubernetes, Helm, etc.)
