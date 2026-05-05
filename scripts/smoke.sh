#!/usr/bin/env bash
# End-to-end smoke test for the shop microservices stack.
# Brings everything up, exercises the full saga, tears down.

set -euo pipefail

BASE="http://localhost:8080/api/v1"

cleanup() {
    echo
    echo "--- tearing down ---"
    docker compose down -v >/dev/null 2>&1 || true
}
trap cleanup EXIT

echo "--- bringing up stack ---"
docker compose up -d --build >/dev/null 2>&1

echo "--- waiting for gateway /health ---"
for i in {1..60}; do
    if curl -fsS http://localhost:8080/health >/dev/null 2>&1; then
        echo "  ready in ${i}s"
        break
    fi
    sleep 1
    if [ "$i" -eq 60 ]; then
        echo "  TIMEOUT — dumping logs:"
        docker compose logs --tail 50
        exit 1
    fi
done

assert_eq() {
    local name="$1" expected="$2" actual="$3"
    if [ "$expected" != "$actual" ]; then
        echo "  ✗ $name: expected '$expected', got '$actual'"
        exit 1
    fi
    echo "  ✓ $name"
}

# Polls GET /orders/{id} until status equals expected, or times out.
poll_status() {
    local id="$1" expected="$2"
    for i in {1..30}; do
        actual=$(curl -fsS "$BASE/orders/$id" | python3 -c \
            'import sys,json; print(json.load(sys.stdin)["status"])')
        if [ "$actual" = "$expected" ]; then
            echo "  ✓ order $id reached status=$expected after ${i}s"
            return 0
        fi
        sleep 1
    done
    echo "  ✗ order $id never reached status=$expected (last: $actual)"
    exit 1
}

# ---------- successful payment path ----------
echo "--- successful order (alice, product 1 x1, total 2999 = odd → pays) ---"
RESP=$(curl -fsS -X POST "$BASE/orders" \
    -H 'Content-Type: application/json' \
    -d '{"customer_id":"alice","product_id":1,"quantity":1}')
ID1=$(echo "$RESP" | python3 -c 'import sys,json; print(json.load(sys.stdin)["id"])')
INITIAL=$(echo "$RESP" | python3 -c 'import sys,json; print(json.load(sys.stdin)["status"])')
assert_eq "initial status" "pending_payment" "$INITIAL"
poll_status "$ID1" "paid"

# ---------- failed payment + saga compensation ----------
echo "--- failed payment (alice, product 1 x2, total 5998 = even → fails) ---"
RESP=$(curl -fsS -X POST "$BASE/orders" \
    -H 'Content-Type: application/json' \
    -d '{"customer_id":"alice","product_id":1,"quantity":2}')
ID2=$(echo "$RESP" | python3 -c 'import sys,json; print(json.load(sys.stdin)["id"])')
poll_status "$ID2" "cancelled"

# Verify stock was restored. We spent qty=1 on the success and qty=2 on
# the failure (then released 2). Net spent: 1. Original stock was 50.
STOCK=$(docker compose exec -T db_inventory psql -U inventory -d inventorydb \
    -t -A -c "SELECT stock FROM products WHERE id = 1;")
STOCK=$(echo "$STOCK" | tr -d '[:space:]')
assert_eq "stock after compensation" "49" "$STOCK"

# ---------- still-synchronous failures ----------
echo "--- out-of-stock returns 409 (synchronous, before any event) ---"
CODE=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/orders" \
    -H 'Content-Type: application/json' \
    -d '{"customer_id":"bob","product_id":4,"quantity":1}')
assert_eq "status" "409" "$CODE"

echo "--- direct gRPC call without token is rejected ---"
CODE=$(grpcurl -plaintext -d '{"id":1}' \
    localhost:9001 shopapi.orders.v1.Orders/GetOrder 2>&1 | grep -c "Unauthenticated" || true)
[ "$CODE" -ge 1 ] && echo "  ✓ unauthenticated call rejected" || (echo "  ✗ auth not enforced"; exit 1)

echo
echo "ALL CHECKS PASSED ✓"
