FROM node:24-alpine AS admin-ui-builder

WORKDIR /src

COPY package.json package-lock.json ./
COPY internal/admin/ui ./internal/admin/ui
RUN npm ci
RUN npm run admin:build

# ── Stage 1: builder ─────────────────────────────────────────────────────────
FROM golang:1.25-alpine AS builder

RUN apk add --no-cache ca-certificates git make

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=admin-ui-builder /src/internal/admin/dist ./internal/admin/dist
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath -ldflags="-s -w -extldflags=-static" \
    -o /out/contextdb ./cmd/contextdb \
    && mkdir -p /out/data

# ── Stage 2: runtime ─────────────────────────────────────────────────────────
FROM scratch

LABEL org.opencontainers.image.title="contextdb" \
      org.opencontainers.image.description="Bitemporal epistemic graph-vector database" \
      org.opencontainers.image.source="https://github.com/antiartificial/contextdb" \
      org.opencontainers.image.licenses="MIT"

COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /out/contextdb /contextdb
COPY --from=builder --chown=65532:65532 /out/data /data

ENV CONTEXTDB_GRPC_ADDR="0.0.0.0:7700" \
    CONTEXTDB_REST_ADDR="0.0.0.0:7701" \
    CONTEXTDB_OBS_ADDR="0.0.0.0:7702"

USER 65532:65532

VOLUME ["/data"]

EXPOSE 7700 7701 7702

ENTRYPOINT ["/contextdb"]
