---
title: RBAC
---

# Role-Based Access Control

contextdb supports exact-match token RBAC for multi-tenant deployments via `CONTEXTDB_AUTH_TOKENS` (or `--auth-tokens`). Configured tokens encode tenant identity and permissions, and middleware enforces authentication, tenant isolation, and role checks across REST, GraphQL, gRPC, and Admin API endpoints.

## Token format

Tokens follow a colon-delimited format passed as a JSON array in `CONTEXTDB_AUTH_TOKENS`:

```
tenant:permissions:secret
```

| Segment | Description | Example |
|:--------|:------------|:--------|
| `tenant` | Tenant identifier | `acme-corp` |
| `permissions` | Comma-separated permission list | `read,write` |
| `secret` | Authentication secret | `sk-abc123` |

Example configuration:

```bash
export CONTEXTDB_AUTH_TOKENS='[
  "acme-corp:read:sk-viewer-token",
  "acme-corp:read,write:sk-editor-token",
  "acme-corp:admin:sk-admin-token"
]'
```

Only exact configured tokens are accepted (compared in constant time). Syntactically valid tokens that are not in the configured registry are rejected with `403 Forbidden`.

## Permissions

| Permission | Allows |
|:-----------|:-------|
| `read` | Retrieve, Query DSL, GetNode, Walk, History, Edges, BeliefDiff, Narrative, Gaps, Consensus |
| `write` | Write, WriteBatch, IngestText, LabelSource, AddEdge, Feedback, Review decisions, Retract |
| `admin` | Source management, snapshots, GDPR erasure, governance policies, API keys, tenant quotas, KMS DEK rotation, acquisition candidate review, metrics, pprof, Admin API |

The `admin` permission implies both `read` and `write`.

## Middleware flow

```mermaid
flowchart TD
    A[Request arrives] --> B{CONTEXTDB_AUTH_TOKENS<br/>configured?}
    B -->|No| C[Local dev mode:<br/>auth disabled]
    C --> E[Allow]
    B -->|Yes| D{Public probe or<br/>static Admin shell?}
    D -->|Yes: /health, /healthz,<br/>/readyz, GET /admin/| E
    D -->|No| G{Authorization:<br/>Bearer token?}
    G -->|No| F[Deny 401]
    G -->|Yes| H{Exact match in<br/>TokenRegistry?}
    H -->|No| K[Deny 403]
    H -->|Yes| I[Bind tenant from token]
    I --> J{X-Tenant-ID matches<br/>or omitted?}
    J -->|No| K
    J -->|Yes| L{Has required<br/>permission for route?}
    L -->|No| K
    L -->|Yes| E

    style E fill:#2ecc71,stroke:#333,color:#fff
    style F fill:#e74c3c,stroke:#333,color:#fff
    style K fill:#e74c3c,stroke:#333,color:#fff
```

## HTTP usage

Pass the token as a Bearer token in the `Authorization` header:

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/write \
  -H "Authorization: Bearer acme-corp:write:sk-secret" \
  -H "Content-Type: application/json" \
  -d '{"content": "...", "source_id": "..."}'
```

The tenant ID from the token is prepended to the namespace: `acme-corp/my-app`. If `X-Tenant-ID` is also sent, it must match the token tenant or the server returns `403`.

## gRPC usage

Set the `authorization` metadata key:

```go
import "google.golang.org/grpc/metadata"

md := metadata.Pairs("authorization", "Bearer acme-corp:write:sk-secret")
ctx := metadata.NewOutgoingContext(ctx, md)
```

## Public endpoints when auth is enabled

When `CONTEXTDB_AUTH_TOKENS` is set, every API request requires a valid token. Only the following endpoints remain public so Kubernetes probes and the browser shell can load:

- `GET /health`, `GET /healthz`, `GET /readyz` on the observe port
- `GET /admin/` static HTML/JS/CSS assets (every `/admin/api/*` call requires an `admin` bearer token)

## Tenant isolation

Each tenant's data is isolated by prepending the authenticated tenant ID to the namespace across REST, GraphQL, gRPC, and Admin APIs. A token for `acme-corp` cannot read or mutate data in `other-corp`, even when namespace names match.

| Token tenant | Request namespace | Effective namespace | Result |
|:-------------|:------------------|:--------------------|:-------|
| `acme-corp` | `my-app` | `acme-corp/my-app` | Allowed |
| `acme-corp` | `my-app` (`X-Tenant-ID: other-corp`) | rejected | Denied (`403`) |
| (missing token, auth enabled) | `my-app` | rejected | Denied (`401`) |
