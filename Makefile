.PHONY: proto sqlc tidy build up down smoke logs ps clean certs clean-certs

certs:
	./scripts/gen-certs.sh

clean-certs:
	rm -rf certs

proto:
	@mkdir -p internal/pb
	protoc \
		--go_out=. --go_opt=module=github.com/samsonthomas951/shopapi \
		--go-grpc_out=. --go-grpc_opt=module=github.com/samsonthomas951/shopapi \
		proto/inventory.proto proto/orders.proto

sqlc:
	sqlc generate

tidy:
	go mod tidy

build:
	go build ./...

up: certs
	docker compose up -d --build

down:
	docker compose down

smoke:
	./scripts/smoke.sh

logs:
	docker compose logs -f

ps:
	docker compose ps

clean:
	docker compose down -v
	rm -rf internal/pb internal/inventory/db internal/orders/db internal/payments/db
