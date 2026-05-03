FROM golang:1.26-alpine AS deps

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

FROM deps AS builder

ARG SERVICE
RUN test -n "$SERVICE" || (echo "SERVICE build-arg required" && false)

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build \
  -trimpath \
  -ldflags="-s -w" \
  -o /out/app ./cmd/${SERVICE}


FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /out/app /app
USER nonroot:nonroot
ENTRYPOINT ["/app"]
