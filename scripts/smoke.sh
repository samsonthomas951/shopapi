#!/usr/bin/env bash
# End-to-end smoke test for the shop microservices stack.
# Brings everything up, exercises the full saga, verifies tracing.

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

echo "--- waiting for jaeger UI ---"
for i in {1..30}; do
    if curl -fsS http://localhost:16686/ >/dev/null 2>&1; then
        echo "  ready in ${i}s"
        break
    fi
    sleep 1
done

assert_eq() {
    local name="$1" expected="$2" actual="$3"
    if [ "$expected" != "$actual" ]; then
        echo "  ✗ $name: expected '$expected', got '$actual'"
        exit 1
    fi
    echo "  ✓ $name"
}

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

STOCK=$(docker compose exec -T db_inventory psql -U inventory -d inventorydb \
    -t -A -c "SELECT stock FROM products WHERE id = 1;")
STOCK=$(echo "$STOCK" | tr -d '[:space:]')
assert_eq "stock after compensation" "49" "$STOCK"

echo "--- out-of-stock returns 409 ---"
CODE=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/orders" \
    -H 'Content-Type: application/json' \
    -d '{"customer_id":"bob","product_id":4,"quantity":1}')
assert_eq "status" "409" "$CODE"

# ---------- traces exported to jaeger ----------
echo "--- waiting for spans to flush (batch timeout 2s) ---"
sleep 4

echo "--- jaeger has spans for all four services ---"
SERVICES=$(curl -fsS 'http://localhost:16686/api/services' \
    | python3 -c 'import sys,json; print(",".join(sorted(json.load(sys.stdin)["data"])))')
for svc in gateway inventory orders payments; do
    case ",$SERVICES," in
        *,${svc},*) echo "  ✓ $svc has traces" ;;
        *) echo "  ✗ $svc missing from jaeger services: got '$SERVICES'"; exit 1 ;;
    esac
done

echo
echo "ALL CHECKS PASSED ✓"
echo
echo "Open http://localhost:16686/ to explore traces."
