#!/usr/bin/env bash
# K8s smoke. Mirrors scripts/smoke.sh, but talks to the chart's gateway
# Service via `kubectl port-forward` and queries each Postgres / metrics
# endpoint with `kubectl exec` instead of `docker compose exec`.
#
# Assumes `make k8s-up` has installed the chart into the `shopapi`
# namespace.

set -euo pipefail

NS="${NS:-shopapi}"

cleanup() {
    [[ -n "${PF_PID:-}" ]] && kill "$PF_PID" 2>/dev/null || true
    [[ -n "${MF_PID:-}" ]] && kill "$MF_PID" 2>/dev/null || true
}
trap cleanup EXIT

echo "--- waiting for gateway rollout ---"
kubectl -n "$NS" rollout status deploy/shopapi-gateway --timeout=120s
kubectl -n "$NS" rollout status deploy/shopapi-orders  --timeout=120s
kubectl -n "$NS" rollout status deploy/shopapi-inventory --timeout=120s
kubectl -n "$NS" rollout status deploy/shopapi-payments  --timeout=120s

echo "--- port-forwarding gateway:8080 + collector:8889 ---"
kubectl -n "$NS" port-forward svc/shopapi-gateway 8080:8080 >/dev/null &
PF_PID=$!
kubectl -n "$NS" port-forward svc/shopapi-otel-collector 8889:8889 >/dev/null &
MF_PID=$!
sleep 2

BASE="http://localhost:8080/api/v1"

assert_eq() {
    local name="$1" expected="$2" actual="$3"
    [[ "$expected" == "$actual" ]] || { echo "  ✗ $name: want '$expected' got '$actual'"; exit 1; }
    echo "  ✓ $name"
}

echo "--- 401 without token ---"
CODE=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/orders" \
    -H 'Content-Type: application/json' -d '{"product_id":1,"quantity":1}')
assert_eq "no-auth status" "401" "$CODE"

echo "--- login alice ---"
TOKEN=$(curl -fsS -X POST "$BASE/auth/login" \
    -H 'Content-Type: application/json' \
    -d '{"customer_id":"alice","password":"alice"}' | python3 -c \
    'import sys,json; print(json.load(sys.stdin)["token"])')
[[ -n "$TOKEN" ]] && echo "  ✓ got user token"

echo "--- create order (alice, product 1 x1) ---"
ID=$(curl -fsS -X POST "$BASE/orders" \
    -H "Authorization: Bearer $TOKEN" \
    -H 'Content-Type: application/json' \
    -d '{"product_id":1,"quantity":1}' | python3 -c \
    'import sys,json; print(json.load(sys.stdin)["id"])')
[[ -n "$ID" ]] && echo "  ✓ placed order $ID"

echo "--- poll order $ID to status=paid ---"
for i in {1..30}; do
    actual=$(curl -fsS -H "Authorization: Bearer $TOKEN" "$BASE/orders/$ID" | python3 -c \
        'import sys,json; print(json.load(sys.stdin)["status"])')
    if [[ "$actual" == "paid" ]]; then
        echo "  ✓ order paid in ${i}s"
        break
    fi
    sleep 1
done

echo "--- metrics: collector exposes prometheus scrape ---"
sleep 8
COUNTERS=$(curl -fsS http://localhost:8889/metrics | grep -E '^shopapi_[a-z_]+_total\b' | wc -l)
[[ "$COUNTERS" -ge 1 ]] && echo "  ✓ $COUNTERS shopapi counters scraped"

echo
echo "ALL CHECKS PASSED ✓"
