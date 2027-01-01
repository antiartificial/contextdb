---
title: System Overview
---

# System Overview

contextdb is a layered system with pluggable storage backends, an auto-embedding pipeline, conflict detection, background workers, hybrid retrieval with token budgets, and boundary security enforcement.

## Component diagram

```mermaid
graph TB
    subgraph Clients
        SDK[Go SDK<br/>pkg/client + pkg/advanced]
        GRPC[gRPC Client<br/>:7700]
        REST[REST + GraphQL + SSE<br/>:7701]
        MCP[MCP 2025-03-26<br/>stdio / HTTP]
        PYSDK[Python SDK + Adapters]
        TSSDK[TypeScript SDK + Adapters]
    end

    subgraph Server & Security Layer
        GS[gRPC Server]
        RS[REST + GraphQL Server]
        MS[MCP Server]
        AUTH[RBAC + OIDC/JWKS<br/>+ API Keys + Tenant Quotas]
        BUS[EventBus<br/>In-Memory / Postgres LISTEN-NOTIFY]
        SSRF[Outbound SSRF Guard<br/>internal/outbound]
        ADM[Svelte 5 Admin UI :7702]
    end

    subgraph Core
        NS[Namespace Manager]
        EMB[Auto-Embedding<br/>OpenAI / Local / LRU Cache]
        WP[Write Path<br/>Admission Gate + Recovery]
        CD[Conflict Detector]
        CL[Credibility Learner]
        RP[Read Path<br/>Hybrid Retrieval + Token Budgets]
        RR[Reranker]
        EX[LLM Extractor]
        CO[RAPTOR Compactor]
        CON[Memory Consolidator]
        RCL[SM-2 Recall Worker]
    end

    subgraph Store Interfaces
        GI[GraphStore]
        VI[VectorIndex]
        KV[KVStore]
        EL[EventLog]
    end

    subgraph Backends
        MEM[Memory<br/>In-process]
        BAD[BadgerDB + HNSW<br/>Embedded]
        PG[Postgres + pgvector<br/>Standard & Scaled + Lag-Aware Replicas]
        HV[HTTPVectorIndex<br/>External Vector Offload]
    end

    subgraph Observe & Ops
        MET[Prometheus /metrics :7702]
        PP[pprof]
        HL[/healthz + /readyz]
        DOC[Doctor CLI]
    end

    SDK --> NS
    GRPC --> GS --> AUTH --> NS
    REST --> RS --> AUTH --> NS
    MCP --> MS --> NS
    RS --> BUS
    ADM --> AUTH
    PYSDK --> RS
    TSSDK --> RS

    NS --> EMB
    EMB --> WP
    EMB --> RP
    WP --> CD
    WP --> EX
    WP --> SSRF
    CD --> CL
    WP --> GI & VI & EL
    RP --> RR
    RP --> GI & VI & KV
    CO --> GI & VI & EL
    CON --> GI & VI & EL
    RCL --> GI & VI

    GI & VI & KV & EL --> MEM
    GI & VI & KV & EL --> BAD
    GI & VI & KV & EL --> PG
    VI --> HV
    DOC --> RS & HL

    style SDK fill:#4a9eff,stroke:#333,color:#fff
    style AUTH fill:#e67e22,stroke:#333,color:#fff
    style MEM fill:#2ecc71,stroke:#333,color:#fff
    style BAD fill:#27ae60,stroke:#333,color:#fff
    style PG fill:#16a085,stroke:#333,color:#fff
```

## Layer responsibilities

### Client layer (`pkg/client`, `pkg/advanced`)
- `DB`: connection handle, analogous to `sql.DB`, plus `DB.Branch` and `DB.View`
- `NamespaceHandle`: scoped read, write, feedback, review, acquisition, consolidation, entity alias, document chunking, governance policy, and snapshot operations
- Four runtime modes: `embedded` (in-memory or BadgerDB), `standard` (Postgres + pgvector), `scaled` (multi-node Postgres with lag-aware read replicas, `LISTEN/NOTIFY` event bus, external HTTP vector offloading, and lease-partitioned sharded workers), and `remote` (gRPC)
- `pkg/advanced`: public re-exports for embedders and Pipe/CQL query DSL parsers

### Server, MCP, & security layer (`internal/server`, `internal/mcp`, `internal/outbound`)
- gRPC server on `:7700` with JSON codec, `WatchEvents` streaming, and unary/stream auth interceptors
- REST and GraphQL server on `:7701` with Go 1.22+ routing patterns, SSE `/events/stream`, request size limits, timeouts, CORS allowlist, and HTTP Prometheus metrics
- Native MCP `2025-03-26` server (`internal/mcp`) exposing Tools, `contextdb://{ns}/*` Resources, and Prompts over `stdio` and Streamable HTTP
- Authentication, authorization, and metering: static `TokenRegistry` RBAC (`tenant:permissions:secret`), zero-dep OIDC/JWKS JWT verification, rotatable KV-backed dynamic API keys (`/v1/admin/keys`), and per-tenant QPS/storage quotas (`/v1/admin/tenants/{id}/quota`)
- Envelope encryption (`store.EncryptedGraphStore`) with local, HashiCorp Vault, AWS KMS, and GCP KMS providers plus online DEK rotation (`/v1/admin/kms/rotate`)
- Distributed `EventBus` (`NewPostgresEventBus` over `LISTEN/NOTIFY`) fanning out live SSE and gRPC belief events across stateless replicas
- Dial-time SSRF protection (`internal/outbound`) blocking private, loopback, link-local, and cloud metadata IPs on webhook and connector calls
- Observe server on `:7702` with Prometheus `/metrics`, OTLP tracing export, pprof, `/healthz`, `/readyz` (live backend `Ping`), and the embedded Svelte 5 Admin UI

### Embedding (`internal/embedding`)
- Auto-embeds text when `Options.Embedder` is configured
- Providers: OpenAI-compatible and local HTTP endpoints
- LRU cache with SHA-256 text hashing avoids redundant API calls

### Write path (`internal/ingest`)
- Source resolution and Bayesian credibility lookup
- Admission gate: credibility floor, near-duplicate detection, novelty threshold
- Conflict detection: identifies contradictions, creates `contradicts` edges
- Credibility learning: Bayesian updates adjust source trust over time
- Pending write intents and crash-recovery replay

### Read path (`internal/retrieval`)
- Concurrent fan-out: vector ANN search, lexical search, graph traversal, and session context
- Fusion: deduplicate and merge candidates with Reciprocal Rank Fusion
- Scoring: composite score with caller-supplied weights and explainable score breakdowns
- Reranking: optional LLM cross-encoder reranking after fusion
- Token budgets: `RetrieveBudgeted` (`max_tokens`) packs top results inside an exact or estimated context window

### Background workers (`internal/compact`)
- **RAPTOR compaction**: hierarchical summarisation
- **Memory consolidation**: episodic to semantic promotion via LLM
- **Active recall**: SM-2 spaced-repetition review scheduling over due memories
- **GDPR erasure**: audit-trailed retraction across graph, vectors, KV, and event log

### Snapshot/restore (`internal/snapshot`)
- Lossless NDJSON export and import per namespace preserving all node versions
- Supports full namespace dump or seed-based BFS subgraph export

### Store interfaces (`internal/store`)
- `GraphStore`: bi-temporal node/edge CRUD, versioning, lexical search, walk
- `VectorIndex`: ANN search, index, delete
- `KVStore`: key-value with TTL (caching, sessions)
- `EventLog` + `EventLookup`: append-only temporal event stream with indexed point lookups

### Backends
- **Memory**: in-process maps and slices, zero dependencies
- **BadgerDB + HNSW**: embedded persistent storage with lexical inverted index, optional int8 vector quantization, and periodic value-log GC in a single binary
- **Postgres + pgvector**: production backend (migrations `001`-`008`) with recursive CTE graph traversal, `pg_trgm` + BM25 lexical search, `<=>` HNSW vector search, declarative event partitioning, lag-aware read-replica failover (`ReplicaLagAwareGraphStore` / `ReplicaLagAwareVectorIndex`), and transactional advisory locks
- **HTTPVectorIndex**: pluggable external HTTP vector adapter for offloading high-cardinality ANN search in `ModeScaled`

## Project layout

```
contextdb/
├── api/                     # OpenAPI 3.1 spec and gRPC protobuf contract
├── cmd/contextdb/           # server and CLI entrypoint (serve, mcp, shell, doctor, snapshot, eval, worker, repair)
├── internal/
│   ├── core/                # domain types: Node, Edge, Source, ScoreParams, EntityAliasStore, GovernancePolicy
│   ├── store/               # store interfaces, KMS encryption wrapper, lag-aware replica router, HTTPVectorIndex
│   │   ├── memory/          # in-process backend
│   │   ├── badger/          # BadgerDB + HNSW (optional int8) backend
│   │   ├── postgres/        # Postgres + pgvector + partitioned events backend
│   │   └── remote/          # gRPC remote store client
│   ├── embedding/           # auto-embedding pipeline and LRU cache
│   ├── extract/             # LLM entity/relation extraction and document chunking
│   ├── ingest/              # write path: admission, semantic/NLI conflict detection, credibility, recovery
│   ├── compact/             # RAPTOR compaction, sleep consolidation, SM-2 recall, signed GDPR erasure, sharded leases
│   ├── retrieval/           # read path: fusion, BM25 lexical search, scoring, HTTP reranking, token budgets
│   ├── dsl/                 # Pipe and CQL query parsers
│   ├── server/              # gRPC + REST + GraphQL + RBAC/OIDC + API keys + tenant quotas + EventBus
│   ├── mcp/                 # native MCP 2025-03-26 JSON-RPC server (Tools, Resources, Prompts)
│   ├── evalcorpus/          # external JSONL corpus evaluator
│   ├── outbound/            # SSRF-safe outbound HTTP client and URL allowlists
│   ├── doctor/              # health, readiness, migration, backup, and store-consistency checks
│   ├── admin/               # embedded Svelte 5 admin dashboard UI
│   ├── snapshot/            # NDJSON export/import with incremental deltas and manifests
│   ├── namespace/           # mode presets and config
│   └── observe/             # Prometheus metrics, OTLP tracing, pprof, /healthz, /readyz
├── pkg/
│   ├── client/              # Go SDK (namespaces, branches, virtual views, governance)
│   └── advanced/            # embedder and DSL re-exports
├── sdk/
│   ├── python/              # Python SDK (sync + async + framework adapters)
│   └── typescript/          # TypeScript SDK (ESM + framework adapters)
├── deploy/                  # Helm chart and Grafana SRE dashboard
└── bench/                   # standardized LongMemEval/LoCoMo/Contradiction-Stress, sourced, and adversarial suites
```
