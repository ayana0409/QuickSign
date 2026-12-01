# syntax=docker/dockerfile:1

# ==============================================================================
# Stage 1: Build & Test Gate (Go vet + race-enabled unit tests before binary build)
# Debian glibc builder is used so `go test -race` (ThreadSanitizer) works reliably.
# ==============================================================================
FROM golang:1.27 AS builder

WORKDIR /app
ENV GOTOOLCHAIN=auto

# Cache Go module downloads separately from source code changes
COPY go.mod go.sum ./
RUN --mount=type=cache,id=go-mod,target=/go/pkg/mod \
    go mod download

COPY . .

# CI Test Gate: abort Docker build immediately if static analysis or tests fail
RUN --mount=type=cache,id=go-mod,target=/go/pkg/mod \
    --mount=type=cache,id=go-build,target=/root/.cache/go-build \
    go vet ./... && CGO_ENABLED=1 go test -v -race ./...

# Compile statically linked Linux binary for minimal Alpine runtime
RUN --mount=type=cache,id=go-mod,target=/go/pkg/mod \
    --mount=type=cache,id=go-build,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/crypto-engine ./cmd/server

# ==============================================================================
# Stage 2: Minimal Non-Root Runtime
# ==============================================================================
FROM alpine:3.21 AS runtime

RUN apk add --no-cache ca-certificates wget tzdata \
    && addgroup -S quicksign \
    && adduser -S -G quicksign quicksign

WORKDIR /app
COPY --from=builder /out/crypto-engine /app/crypto-engine

USER quicksign

EXPOSE 50051 50052

HEALTHCHECK --interval=15s --timeout=5s --start-period=10s --retries=5 \
    CMD wget -qO- http://127.0.0.1:50052/health >/dev/null || exit 1

ENTRYPOINT ["/app/crypto-engine"]
