#!/usr/bin/env bash
# End-to-end smoke test for the shop microservices stack.
# Brings everything up, exercises the public REST API, tears down.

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

echo "--- create order (alice, product 1 x2) ---"
RESP=$(curl -fsS -X POST "$BASE/orders" \
    -H 'Content-Type: application/json' \
    -d '{"customer_id":"alice","product_id":1,"quantity":2}')
ID=$(echo "$RESP" | python3 -c 'import sys,json; print(json.load(sys.stdin)["id"])')
TOTAL=$(echo "$RESP" | python3 -c 'import sys,json; print(json.load(sys.stdin)["total_cents"])')
echo "  created id=$ID total_cents=$TOTAL"
assert_eq "total_cents" "5998" "$TOTAL"   # 2999 * 2

echo "--- get order ---"
RESP=$(curl -fsS "$BASE/orders/$ID")
STATUS=$(echo "$RESP" | python3 -c 'import sys,json; print(json.load(sys.stdin)["status"])')
assert_eq "status" "created" "$STATUS"

echo "--- list orders for alice ---"
RESP=$(curl -fsS "$BASE/orders?customer_id=alice")
COUNT=$(echo "$RESP" | python3 -c 'import sys,json; print(len(json.load(sys.stdin)["data"]))')
[ "$COUNT" -ge 1 ] && echo "  ✓ list has $COUNT order(s)" || (echo "  ✗ no orders found"; exit 1)

echo "--- out-of-stock returns 409 ---"
CODE=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/orders" \
    -H 'Content-Type: application/json' \
    -d '{"customer_id":"bob","product_id":4,"quantity":1}')
assert_eq "status" "409" "$CODE"

echo "--- unknown product returns 404 ---"
CODE=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/orders" \
    -H 'Content-Type: application/json' \
    -d '{"customer_id":"bob","product_id":99999,"quantity":1}')
assert_eq "status" "404" "$CODE"

echo "--- bad JSON returns 400 ---"
CODE=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/orders" \
    -H 'Content-Type: application/json' \
    -d '{"customer_id":"alice","product_id":1}')
assert_eq "status" "400" "$CODE"

echo "--- ordering more than stock for product 2 (limit=20, request 25) returns 409 ---"
CODE=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/orders" \
    -H 'Content-Type: application/json' \
    -d '{"customer_id":"greedy","product_id":2,"quantity":25}')
assert_eq "status" "409" "$CODE"

echo
echo "ALL CHECKS PASSED ✓"
