.PHONY: proto sqlc tidy build up down smoke logs ps clean certs clean-certs \
        helm-lint helm-template k8s-up k8s-down smoke-k8s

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

# -------- Kubernetes / Helm --------

helm-lint:
	helm lint deploy/helm/shopapi

helm-template:
	helm template shopapi deploy/helm/shopapi

# `make k8s-up` brings up a local kind cluster, side-loads the freshly
# built service images so the cluster doesn't try to pull from a
# registry that doesn't exist, then helm-installs the chart. cert-manager
# must already be installed in the cluster for mTLS Secrets to populate.
k8s-up:
	@command -v kind >/dev/null || { echo "need kind: https://kind.sigs.k8s.io"; exit 1; }
	@command -v helm >/dev/null || { echo "need helm"; exit 1; }
	kind get clusters | grep -q '^shopapi$$' || kind create cluster --name shopapi
	kubectl cluster-info --context kind-shopapi
	# cert-manager: install if not present.
	kubectl get ns cert-manager >/dev/null 2>&1 || \
	    kubectl apply -f https://github.com/cert-manager/cert-manager/releases/download/v1.16.1/cert-manager.yaml
	kubectl wait --for=condition=Available --timeout=180s -n cert-manager deploy --all
	docker compose build
	for img in shopapi-gateway shopapi-orders shopapi-inventory shopapi-payments; do \
	    kind load docker-image --name shopapi $$img:latest ; \
	done
	helm upgrade --install shopapi deploy/helm/shopapi \
	    --create-namespace --namespace shopapi --wait --timeout 5m

k8s-down:
	-helm uninstall -n shopapi shopapi
	-kind delete cluster --name shopapi

smoke-k8s:
	./scripts/smoke-k8s.sh
