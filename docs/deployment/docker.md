---
title: Docker
---

# Docker

## Standalone (embedded mode)

```bash
# Build
docker build -t contextdb:dev .

# Run with persistent storage
docker run --rm \
  -p 7700:7700 \
  -p 7701:7701 \
  -p 7702:7702 \
  -v contextdb-data:/data \
  -e CONTEXTDB_DATA_DIR=/data \
  contextdb:dev
```

The Docker image is built from `scratch`: no shell, no OS, just the static binary and TLS certificates. Image size is typically under 20MB.

## With Postgres (Docker Compose)

```bash
docker compose up --build
```

The included `docker-compose.yml` starts contextdb with a Postgres + pgvector backend:

```yaml
services:
  contextdb:
    build: .
    ports:
      - "7700:7700"   # gRPC
      - "7701:7701"   # REST
      - "7702:7702"   # Observe & Admin UI
    environment:
      - CONTEXTDB_MODE=standard
      - CONTEXTDB_LOG_LEVEL=info
      - CONTEXTDB_DSN=postgres://contextdb:contextdb@postgres:5432/contextdb?sslmode=disable
    depends_on:
      postgres:
        condition: service_healthy

  postgres:
    image: pgvector/pgvector:pg16
    ports:
      - "5432:5432"
    environment:
      POSTGRES_DB: contextdb
      POSTGRES_USER: contextdb
      POSTGRES_PASSWORD: contextdb
    volumes:
      - pg-data:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U contextdb"]
      interval: 5s
      timeout: 3s
      retries: 5

volumes:
  pg-data:
```

## Dockerfile

The multi-stage Dockerfile builds the embedded Admin UI with Node 24, compiles a static Go 1.25 binary, and runs as non-root `65532:65532` in `scratch` with `/data` owned by `65532:65532`:

```dockerfile
FROM node:24-alpine AS admin-ui-builder
WORKDIR /src
COPY package.json package-lock.json ./
COPY internal/admin/ui ./internal/admin/ui
RUN npm ci && npm run admin:build

FROM golang:1.25-alpine AS builder
RUN apk add --no-cache ca-certificates git make
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=admin-ui-builder /src/internal/admin/dist ./internal/admin/dist
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath -ldflags="-s -w -extldflags=-static" \
    -o /out/contextdb ./cmd/contextdb && mkdir -p /out/data

FROM scratch
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /out/contextdb /contextdb
COPY --from=builder --chown=65532:65532 /out/data /data
USER 65532:65532
VOLUME ["/data"]
EXPOSE 7700 7701 7702
ENTRYPOINT ["/contextdb"]
```

## CI/CD

The GitHub Actions workflow builds, tests, and pushes to `ghcr.io` on every push to `main`:

```bash
# Pull the latest image
docker pull ghcr.io/antiartificial/contextdb:latest

# Run it
docker run --rm -p 7701:7701 ghcr.io/antiartificial/contextdb:latest
```

Tags:
- `latest`: latest main branch build
- `sha-<commit>`: specific commit
- `main`: branch tag
