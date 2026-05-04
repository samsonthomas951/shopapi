# syntax=docker/dockerfile:1.7
FROM golang:1.26-alpine AS deps

ENV GOMODCACHE=/go/pkg/mod GOCACHE=/root/.cache/go-build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

FROM deps AS builder

ARG SERVICE
RUN test -n "$SERVICE" || (echo "SERVICE build-arg required" && false)

COPY . .

# Cache mounts let parallel per-service builds share the module + build cache.
# -p=2 caps compiler parallelism per invocation so 4 concurrent builds don't
# spawn 4*NCPU compile workers and OOM-kill themselves with internal compiler
# errors.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build \
  -trimpath \
  -p=2 \
  -ldflags="-s -w" \
  -o /out/app ./cmd/${SERVICE}


FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /out/app /app
USER nonroot:nonroot
ENTRYPOINT ["/app"]
