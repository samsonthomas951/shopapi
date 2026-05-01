.PHONY: proto sqlc tidy build clean

proto:
	@mkdir -p internal/pb
	protoc \
		--go_out=. --go_opt=module=github.com/samsonthomas951/shopapi \
		--go-grpc_out=. --go-grpc_opt=module=github.com/samsonthomas951/shopapi \
		proto/inventory.proto proto/orders.proto

tidy:
	go mod tidy

build:
	go build ./...
