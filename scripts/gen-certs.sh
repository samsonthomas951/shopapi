#!/usr/bin/env bash
# Generate a self-signed CA and per-service leaf certs for mTLS.
#
# Layout:
#   certs/
#     ca.crt        ca.key            <- root, trusted by every service
#     gateway/tls.crt tls.key
#     orders/tls.crt  tls.key
#     inventory/tls.crt tls.key
#
# Each leaf cert has SANs for both the docker-compose service name and the
# K8s in-cluster DNS name, so the same artefacts work in either runtime.
#
# Idempotent: existing files are not overwritten. Delete the certs/ dir
# (or run `make clean-certs`) to force regeneration.

set -euo pipefail

CERT_ROOT="${CERT_ROOT:-certs}"
DAYS_CA=3650
DAYS_LEAF=825   # browsers/iOS reject leafs >825d
SERVICES=(gateway orders inventory)

mkdir -p "$CERT_ROOT"

# ---------- CA ----------
if [ ! -f "$CERT_ROOT/ca.crt" ]; then
    echo "  generating CA"
    openssl genrsa -out "$CERT_ROOT/ca.key" 4096 2>/dev/null
    openssl req -x509 -new -nodes -key "$CERT_ROOT/ca.key" \
        -sha256 -days "$DAYS_CA" \
        -subj "/CN=shopapi-dev-ca" \
        -out "$CERT_ROOT/ca.crt" 2>/dev/null
else
    echo "  CA already exists, skipping"
fi

# ---------- leaf certs ----------
for svc in "${SERVICES[@]}"; do
    dir="$CERT_ROOT/$svc"
    mkdir -p "$dir"

    if [ -f "$dir/tls.crt" ] && [ -f "$dir/tls.key" ]; then
        echo "  $svc cert already exists, skipping"
        continue
    fi

    echo "  generating $svc cert"
    cnf="$(mktemp)"
    cat >"$cnf" <<EOF
[req]
distinguished_name = req_dn
req_extensions     = req_ext
prompt             = no

[req_dn]
CN = $svc

[req_ext]
keyUsage         = critical, digitalSignature, keyEncipherment
extendedKeyUsage = serverAuth, clientAuth
subjectAltName   = @san

[san]
DNS.1 = $svc
DNS.2 = $svc.shopapi.svc.cluster.local
DNS.3 = localhost
IP.1  = 127.0.0.1
EOF

    openssl genrsa -out "$dir/tls.key" 2048 2>/dev/null
    openssl req -new -key "$dir/tls.key" -config "$cnf" -out "$dir/tls.csr" 2>/dev/null
    openssl x509 -req -in "$dir/tls.csr" \
        -CA "$CERT_ROOT/ca.crt" -CAkey "$CERT_ROOT/ca.key" -CAcreateserial \
        -out "$dir/tls.crt" \
        -days "$DAYS_LEAF" -sha256 \
        -extensions req_ext -extfile "$cnf" 2>/dev/null
    rm -f "$dir/tls.csr" "$cnf"

    # The CA is mounted into the same dir as tls.crt/tls.key for ergonomics
    # (one volume mount per service in compose).
    cp "$CERT_ROOT/ca.crt" "$dir/ca.crt"
done

# Permissions: keys are world-readable for dev so non-root containers can
# read them off bind-mounts. Real production deployments rely on K8s
# Secret mode bits / Vault / SOPS, not on filesystem perms here.
chmod 644 "$CERT_ROOT"/ca.key
for svc in "${SERVICES[@]}"; do
    chmod 644 "$CERT_ROOT/$svc/tls.key"
done

echo "  done. certs written to $CERT_ROOT/"
