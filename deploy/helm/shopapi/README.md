# shopapi Helm chart

Renders the full shopapi stack (gateway, orders, inventory, payments) plus
its dependencies (Postgres x3, NATS JetStream, OTel Collector, Jaeger) into
a single Helm release.

```
helm install shopapi deploy/helm/shopapi --namespace shopapi --create-namespace
```

Or, for a one-shot kind cluster:

```
make k8s-up      # creates kind cluster, installs cert-manager, helm-installs the chart
make smoke-k8s   # end-to-end check (login → order → metrics)
make k8s-down    # tears it all down
```

## Layout

| Template                 | What it produces                                         |
|--------------------------|----------------------------------------------------------|
| `secrets.yaml`           | JWT secrets and per-DB passwords. Demo defaults — replace via overlay or ExternalSecrets in real envs. |
| `configmaps.yaml`        | OTel Collector config (mirrors `deploy/otel-collector-config.yaml`). |
| `postgres-{svc}.yaml`    | Per-service StatefulSet + headless Service. Single replica; for prod, use a Postgres operator (CloudNativePG / Zalando). |
| `nats.yaml`              | StatefulSet with JetStream PVC. |
| `jaeger.yaml`            | Deployment + Service. UI on port 16686. |
| `otel-collector.yaml`    | Deployment + Service. OTLP in (`4317/4318`), Prometheus out (`8889`). Pod restarts on config change via `checksum/config` annotation. |
| `migrations-job.yaml`    | Three Helm hook Jobs (`pre-install,pre-upgrade`) running `migrate/migrate` against each DB. Source SQL is mounted from a generated ConfigMap; the chart-root `migrations/` symlink lets `.Files.Glob` see the in-tree migrations. |
| `certificates.yaml`      | cert-manager `Issuer` + per-service `Certificate` resources. Each cert lands in a `kubernetes.io/tls` Secret named `shopapi-<svc>-tls`, mounted at `/certs` in the corresponding Deployment. |
| `gateway.yaml` / `orders.yaml` / `inventory.yaml` / `payments.yaml` | Service Deployments. Each pulls TLS from its `<svc>-tls` Secret, the inter-service JWT from `shopapi-jwt`, and DB credentials from `shopapi-<svc>-db`. |

## Choices and trade-offs

### Stateful infrastructure ships with the chart
Postgres, NATS, Jaeger and the Collector are all in-chart Deployments /
StatefulSets — same as `docker-compose.yml`. That keeps `make k8s-up`
self-contained but means you'll outgrow this for production:

- For Postgres, swap to **CloudNativePG** or the Zalando operator. Both
  expose a custom resource that this chart could `dependency` on.
- For NATS, use the **NATS Helm chart** (multi-replica with leader
  election) instead of the bare StatefulSet here.
- Jaeger as a single Deployment has no persistence — it's correct for
  a demo, wrong for prod. Real installs run **jaegertracing/jaeger-operator**
  pointed at Elasticsearch / OpenSearch.

### mTLS via cert-manager
`templates/certificates.yaml` provisions a self-signed Issuer and per-service
Certificates. cert-manager populates each `Secret` with `tls.crt`, `tls.key`,
and `ca.crt`, which match what `internal/tlsutil` expects. The `dnsNames`
list covers both bare service names (`orders`) and the in-cluster FQDN
(`shopapi-orders.shopapi.svc.cluster.local`), so peer verification works
regardless of how callers resolve the service.

For prod, point `issuerRef` at a real CA (Vault PKI, SPIRE, your internal
PKI). The leaf shape doesn't change.

### Migrations as a pre-install hook
`migrate/migrate` runs once per release in a Helm hook Job. SQL files
travel via a generated ConfigMap built from `chart-root/migrations/*.sql`
(symlink to the repo's `/migrations`). When the chart is split into its
own repo, swap to a sidecar that pulls a versioned migrations image —
the in-tree symlink approach doesn't survive `helm package`.

### Single payments replica
`payments` consumer joins a NATS JetStream durable consumer with no queue
group, so multiple replicas would compete for messages without dedup. The
existing `UNIQUE(order_id)` plus the outbox pattern make duplicate
deliveries safe, but it's still a question worth answering before scaling
out — left as `replicas: 1` for the demo.

## Production overlay sketch

```yaml
# values-prod.yaml
secrets:
  jwtSecret: ""           # <- delete; use ExternalSecrets
  userJwtSecret: ""
  ordersDbPassword: ""
  inventoryDbPassword: ""
  paymentsDbPassword: ""
otel:
  tracesSamplerArg: "0.05"   # head-sample 5%; turn on collector tail_sampling for richer policies
gateway:
  replicas: 4
  service:
    type: LoadBalancer
postgres:
  storageClassName: gp3      # whatever your cluster provides
  storage: 50Gi
```
