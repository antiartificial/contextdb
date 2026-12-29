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
        REST[REST + GraphQL<br/>:7701]
        PYSDK[Python SDK]
        TSSDK[TypeScript SDK]
    end

    subgraph Server & Security Layer
        GS[gRPC Server]
        RS[REST + GraphQL Server]
        AUTH[TokenRegistry RBAC<br/>+ Tenant Isolation]
        SSRF[Outbound SSRF Guard<br/>internal/outbound]
        ADM[Admin UI :7702]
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
        PG[Postgres + pgvector<br/>Standard]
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
    DOC --> RS & HL

    style SDK fill:#4a9eff,stroke:#333,color:#fff
    style AUTH fill:#e67e22,stroke:#333,color:#fff
    style MEM fill:#2ecc71,stroke:#333,color:#fff
    style BAD fill:#27ae60,stroke:#333,color:#fff
    style PG fill:#16a085,stroke:#333,color:#fff
```

## Layer responsibilities

### Client layer (`pkg/client`, `pkg/advanced`)
- `DB`: connection handle, analogous to `sql.DB`
- `NamespaceHandle`: scoped read, write, feedback, review, acquisition, and snapshot operations
- Three modes: embedded (in-memory or BadgerDB), standard (Postgres + pgvector), and remote (gRPC)
- `pkg/advanced`: public re-exports for embedders and Pipe/CQL query DSL parsers

### Server & security layer (`internal/server`, `internal/outbound`)
- gRPC server on `:7700` with JSON codec and unary/stream auth interceptors
- REST and GraphQL server on `:7701` with Go 1.22+ routing patterns, request size limits, timeouts, CORS allowlist, and HTTP Prometheus metrics
- Exact-match `TokenRegistry` RBAC (`tenant:permissions:secret`) with strict tenant isolation across REST, GraphQL, gRPC, and Admin APIs
- Dial-time SSRF protection (`internal/outbound`) blocking private, loopback, link-local, and cloud metadata IPs on webhook and connector calls
- Observe server on `:7702` with Prometheus `/metrics`, pprof, `/healthz`, `/readyz` (live backend `Ping`), and the embedded Admin UI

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
- **BadgerDB + HNSW**: embedded persistent storage with periodic value-log GC, single binary
- **Postgres + pgvector**: production backend with recursive CTE graph traversal, `pg_trgm` lexical search, `<=>` vector search, and transactional advisory migration locks

## Project layout

```
contextdb/
├── api/                     # OpenAPI 3.1 spec and gRPC protobuf contract
├── cmd/contextdb/           # server and CLI entrypoint
├── internal/
│   ├── core/                # domain types: Node, Edge, Source, ScoreParams
│   ├── store/               # store interfaces
│   │   ├── memory/          # in-process backend
│   │   ├── badger/          # BadgerDB + HNSW backend
│   │   ├── postgres/        # Postgres + pgvector backend
│   │   └── remote/          # gRPC remote store client
│   ├── embedding/           # auto-embedding pipeline and LRU cache
│   ├── extract/             # LLM entity/relation extraction
│   ├── ingest/              # write path: admission, conflict detection, credibility, recovery
│   ├── compact/             # RAPTOR compaction, consolidation, SM-2 recall, GDPR erasure
│   ├── retrieval/           # read path: fusion, lexical search, scoring, reranking, token budgets
│   ├── dsl/                 # Pipe and CQL query parsers
│   ├── server/              # gRPC + REST + GraphQL + RBAC + HTTP metrics
│   ├── outbound/            # SSRF-safe outbound HTTP client and URL allowlists
│   ├── doctor/              # health, readiness, migration, and backup checks
│   ├── admin/               # embedded Svelte admin dashboard UI
│   ├── snapshot/            # NDJSON export/import
│   ├── namespace/           # mode presets and config
│   └── observe/             # Prometheus metrics, pprof, /healthz, /readyz
├── pkg/
│   ├── client/              # Go SDK
│   └── advanced/            # embedder and DSL re-exports
├── sdk/
│   ├── python/              # Python SDK (sync + async)
│   └── typescript/          # TypeScript SDK (ESM)
├── deploy/helm/contextdb/   # Helm chart
└── bench/                   # benchmarks and sourced evals
```
