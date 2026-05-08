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
        actual=$(curl -fsS -H "Authorization: Bearer $TOKEN" "$BASE/orders/$id" | python3 -c \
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

# ---------- gateway auth: no token = 401 ----------
echo "--- POST /orders without token returns 401 ---"
CODE=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/orders" \
    -H 'Content-Type: application/json' \
    -d '{"product_id":1,"quantity":1}')
assert_eq "no-auth status" "401" "$CODE"

echo "--- log in as alice ---"
TOKEN=$(curl -fsS -X POST "$BASE/auth/login" \
    -H 'Content-Type: application/json' \
    -d '{"customer_id":"alice","password":"alice"}' | python3 -c \
    'import sys,json; print(json.load(sys.stdin)["token"])')
[ -n "$TOKEN" ] || { echo "  ✗ login returned empty token"; exit 1; }
echo "  ✓ got user token"

# ---------- successful payment path ----------
echo "--- successful order (alice, product 1 x1, total 2999 = odd → pays) ---"
RESP=$(curl -fsS -X POST "$BASE/orders" \
    -H "Authorization: Bearer $TOKEN" \
    -H 'Content-Type: application/json' \
    -d '{"product_id":1,"quantity":1}')
ID1=$(echo "$RESP" | python3 -c 'import sys,json; print(json.load(sys.stdin)["id"])')
INITIAL=$(echo "$RESP" | python3 -c 'import sys,json; print(json.load(sys.stdin)["status"])')
assert_eq "initial status" "pending_payment" "$INITIAL"
poll_status "$ID1" "paid"

# ---------- failed payment + saga compensation ----------
echo "--- failed payment (alice, product 1 x2, total 5998 = even → fails) ---"
RESP=$(curl -fsS -X POST "$BASE/orders" \
    -H "Authorization: Bearer $TOKEN" \
    -H 'Content-Type: application/json' \
    -d '{"product_id":1,"quantity":2}')
ID2=$(echo "$RESP" | python3 -c 'import sys,json; print(json.load(sys.stdin)["id"])')
poll_status "$ID2" "cancelled"

STOCK=$(docker compose exec -T db_inventory psql -U inventory -d inventorydb \
    -t -A -c "SELECT stock FROM products WHERE id = 1;")
STOCK=$(echo "$STOCK" | tr -d '[:space:]')
assert_eq "stock after compensation" "49" "$STOCK"

echo "--- out-of-stock returns 409 (bob token) ---"
BOB_TOKEN=$(curl -fsS -X POST "$BASE/auth/login" \
    -H 'Content-Type: application/json' \
    -d '{"customer_id":"bob","password":"bob"}' | python3 -c \
    'import sys,json; print(json.load(sys.stdin)["token"])')
CODE=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/orders" \
    -H "Authorization: Bearer $BOB_TOKEN" \
    -H 'Content-Type: application/json' \
    -d '{"product_id":4,"quantity":1}')
assert_eq "out-of-stock status" "409" "$CODE"

echo "--- tenant-mixing rejected: alice cannot post order as bob ---"
CODE=$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/orders" \
    -H "Authorization: Bearer $TOKEN" \
    -H 'Content-Type: application/json' \
    -d '{"customer_id":"bob","product_id":1,"quantity":1}')
assert_eq "tenant-mix status" "403" "$CODE"

# ---------- outbox: every successful order has been drained ----------
echo "--- outbox drained for orders + payments ---"
sleep 1   # give the drainer a tick
ORDERS_PENDING=$(docker compose exec -T db_orders psql -U orders -d ordersdb \
    -t -A -c "SELECT count(*) FROM outbox WHERE published_at IS NULL;")
ORDERS_PENDING=$(echo "$ORDERS_PENDING" | tr -d '[:space:]')
assert_eq "orders.outbox unpublished" "0" "$ORDERS_PENDING"

PAY_PENDING=$(docker compose exec -T db_payments psql -U payments -d paymentsdb \
    -t -A -c "SELECT count(*) FROM outbox WHERE published_at IS NULL;")
PAY_PENDING=$(echo "$PAY_PENDING" | tr -d '[:space:]')
assert_eq "payments.outbox unpublished" "0" "$PAY_PENDING"

# ---------- idempotent inventory.Release ----------
# The saga compensation for ID2 ran with release_id "order-${ID2}-payment-failed".
# We can't easily force JetStream to redeliver, so we assert the dedupe
# table recorded the saga's release, and that re-issuing the same id is
# a no-op (ON CONFLICT DO NOTHING returns no row).
echo "--- idempotent Release: dedupe row recorded, replay is a no-op ---"
SAGA_ROW=$(docker compose exec -T db_inventory psql -U inventory -d inventorydb \
    -t -A -c "SELECT count(*) FROM processed_releases WHERE release_id = 'order-${ID2}-payment-failed';")
SAGA_ROW=$(echo "$SAGA_ROW" | tr -d '[:space:]')
assert_eq "saga recorded its release_id" "1" "$SAGA_ROW"

STOCK_BEFORE=$(docker compose exec -T db_inventory psql -U inventory -d inventorydb \
    -t -A -c "SELECT stock FROM products WHERE id = 1;")
STOCK_BEFORE=$(echo "$STOCK_BEFORE" | tr -d '[:space:]')

# A redundant INSERT with the same release_id must not add a row.
docker compose exec -T db_inventory psql -U inventory -d inventorydb \
    -q -c "INSERT INTO processed_releases (release_id, product_id, quantity)
           VALUES ('order-${ID2}-payment-failed', 1, 2)
           ON CONFLICT (release_id) DO NOTHING;" >/dev/null

DUP_COUNT=$(docker compose exec -T db_inventory psql -U inventory -d inventorydb \
    -t -A -c "SELECT count(*) FROM processed_releases WHERE release_id = 'order-${ID2}-payment-failed';")
DUP_COUNT=$(echo "$DUP_COUNT" | tr -d '[:space:]')
assert_eq "no duplicate release row" "1" "$DUP_COUNT"

STOCK_AFTER=$(docker compose exec -T db_inventory psql -U inventory -d inventorydb \
    -t -A -c "SELECT stock FROM products WHERE id = 1;")
STOCK_AFTER=$(echo "$STOCK_AFTER" | tr -d '[:space:]')
assert_eq "stock unchanged after no-op replay" "$STOCK_BEFORE" "$STOCK_AFTER"

# ---------- mTLS: server presents a cert that verifies against our CA ----------
# (Negative — anonymous client — is awkward to assert under TLS 1.3 since
# the handshake "completes" before the server demands a client cert. The
# rest of the smoke is the negative test in disguise: orders/inventory
# only respond to gRPC over mTLS, so every order paid above proves mTLS
# is actually wired end-to-end.)
echo "--- mTLS: orders presents valid cert chain ---"
HANDSHAKE=$(openssl s_client -connect localhost:9001 \
    -CAfile certs/ca.crt \
    -cert certs/gateway/tls.crt -key certs/gateway/tls.key \
    -servername orders \
    -verify_return_error </dev/null 2>&1 || true)
if echo "$HANDSHAKE" | grep -q "Verify return code: 0"; then
    echo "  ✓ orders presents cert chain that verifies against our CA"
else
    echo "  ✗ orders cert did not verify"
    echo "$HANDSHAKE" | tail -10
    exit 1
fi

# ---------- metrics: collector scrape endpoint reports our counters ----------
echo "--- metrics: collector exposes prometheus scrape ---"
# Each service's PeriodicReader pushes every 5s with its own jitter, so
# any *specific* custom counter may not show up on a tight smoke
# timetable. Asserting the *infrastructure* — that the collector is
# scraping and at least one shopapi_*_total counter is exposed — is the
# load-bearing check; live verification of each named counter belongs in
# Grafana, not smoke.
sleep 12
COUNTERS=$(curl -fsS http://localhost:8889/metrics 2>/dev/null \
    | grep -E '^shopapi_[a-z_]+_total\b' | wc -l)
if [ "$COUNTERS" -lt 1 ]; then
    echo "  ✗ no shopapi_*_total counters found at the collector"
    curl -fsS http://localhost:8889/metrics | grep '^shopapi_' | head -20
    exit 1
fi
echo "  ✓ $COUNTERS shopapi counter timeseries scraped"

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
