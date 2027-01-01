# contextdb
**[Documentation](docs/) | [Architecture](docs/architecture/) | [API](docs/api/) | [Quick Start](docs/quick-start.md)**

**The epistemics layer for AI systems — memory that knows what it knows, what it doesn't, and why it believes what it does.**

Most vector databases treat embeddings as the whole story. But AI systems that interact with the real world need facts that expire, sources that lie, memory that decays, and context that matters. contextdb handles all four.

[**Documentation**](https://antiartificial.github.io/contextdb) | [**Quick Start**](https://antiartificial.github.io/contextdb/quick-start) | [**v3.0.1 Release**](docs/releases/v3.0.1.md) | [**MCP Server**](docs/api/mcp.md) | [**OpenAPI**](api/openapi.yaml) | [**GraphQL**](https://antiartificial.github.io/contextdb/api/graphql) | [**Feature Matrix**](https://antiartificial.github.io/contextdb/feature-matrix)

**Current release:** `v3.0.1`. Lean, production-ready embedded, standard Postgres, and multi-node Scaled Mode epistemic memory server with Postgres `LISTEN/NOTIFY` distributed event fan-out, declarative partitioning (migration `008`) and lag-aware read-replica routing, external HTTP vector offloading, lease-partitioned sharded workers, per-tenant resource quotas, Grafana + PrometheusRule SRE observability, `contextdb eval corpus`, MCP `2025-03-26`, `contextdb shell`, CrewAI/PydanticAI/LangGraph/LlamaIndex/Vercel AI/OpenAI Agents adapters, sleep consolidation, canonical entity aliases, HTTP NLI classifier, Admin UI v3, SPDX 2.3 SBOM + SLSA provenance, quorum branches, virtual views, BM25 + HTTP reranker, and OIDC/JWKS + KMS DEK rotation.


## What & Why

**Problem**: AI apps forget context across sessions. Each chat starts fresh. RAG is static. Knowledge graphs don't track trust.

**Solution**: ContextDB is a temporal graph-vector database that remembers, evolves, and validates AI memory.

**30-second demo**:
```bash
# Store a fact with source tracking
curl -X POST http://localhost:7701/v1/namespaces/my-app/write \
  -H "Content-Type: application/json" \
  -d '{"content": "Deploys use blue-green rollout", "source_id": "runbook"}'

# Search with semantic + credibility + recency + utility scoring
curl -X POST http://localhost:7701/v1/namespaces/my-app/retrieve \
  -H "Content-Type: application/json" \
  -d '{"text": "How do deploys work?", "top_k": 5}'

# Inspect the graph-shaped API
curl -X POST http://localhost:7701/graphql \
  -H "Content-Type: application/json" \
  -d '{"query":"{ search(namespace:\"my-app\", query:\"deploy\", limit:5) { nodes { id content score scoreBreakdown { similarity confidence recency utility } } } }"}'
```

**Why you need it**:
| Without ContextDB | With ContextDB |
|-------------------|----------------|
| "I don't know" | "Based on yesterday's standup (high credibility)..." |
| Static RAG dumps | Temporal versioning - facts evolve |
| All sources equal | Bayesian credibility propagation |
| "I can't explain my reasoning" | Narrative retrieval with evidence chains and citations |
| Uncalibrated confidence | Platt scaling: 0.7 confidence means 70% true |
| Forget-nothing or forget-everything | GDPR erasure, interference protection, cascade retraction |

See [docs/concepts/credibility.md](docs/concepts/credibility.md) and [docs/concepts/sm2.md](docs/concepts/sm2.md).
## Architecture

```mermaid
graph LR
    subgraph Client SDKs
        GO[Go SDK]
        PY[Python SDK]
        TS[TypeScript SDK]
    end

    subgraph Server & Security
        AUTH[RBAC + OIDC/JWKS + Tenant Quotas]
        GRPC[gRPC :7700]
        REST[REST + GraphQL :7701]
        MCP[MCP 2025-03-26 stdio / HTTP]
        OBS[Observe + Admin UI :7702]
        SSRF[Outbound SSRF Guard]
    end

    subgraph Core Pipeline
        EMB[Auto-Embedding + LRU Cache]
        ING[Ingest + Conflict Detection]
        RET[Hybrid Retrieval + Token Budgets]
        BG[Consolidation + SM-2 Recall]
    end

    subgraph Backends
        MEM[Memory]
        BAD[BadgerDB + HNSW]
        PG[Postgres + pgvector]
    end

    GO --> GRPC
    PY --> REST
    TS --> REST
    GRPC --> AUTH
    REST --> AUTH
    MCP --> AUTH
    OBS --> AUTH
    AUTH --> EMB
    EMB --> ING
    EMB --> RET
    ING --> SSRF
    ING --> MEM & BAD & PG
    RET --> MEM & BAD & PG
    BG --> MEM & BAD & PG

    style GRPC fill:#4a9eff,stroke:#333,color:#fff
    style REST fill:#4a9eff,stroke:#333,color:#fff
    style AUTH fill:#e67e22,stroke:#333,color:#fff
    style MEM fill:#2ecc71,stroke:#333,color:#fff
    style BAD fill:#27ae60,stroke:#333,color:#fff
    style PG fill:#16a085,stroke:#333,color:#fff
```

## Five lines to a working database

**Go:**
```go
db := client.MustOpen(client.Options{})
defer db.Close()

ns := db.Namespace("my-app", namespace.ModeGeneral)
res, _ := ns.Write(ctx, client.WriteRequest{
    Content:  "Go 1.22 added routing patterns to net/http",
    SourceID: "docs-crawler",  // tracks credibility of this source over time
    Vector:   embedding,       // or omit — auto-embedded when an Embedder is configured
})
results, _ := ns.Retrieve(ctx, client.RetrieveRequest{
    Vector: queryVec,
    TopK:   5, // return the 5 highest-scoring results (default: 10)
    // TopK controls the result set size. Lower values (1–5) are faster and
    // more focused — good for single-answer lookups. Higher values (20–50)
    // give the retrieval pipeline more candidates to score, rerank, and
    // diversify — better for RAG contexts where you need broad coverage.
})
```

**Python:**
```python
from contextdb import ContextDB

db = ContextDB("http://localhost:7701")
ns = db.namespace("my-app", mode="general")
ns.write(content="Go 1.22 added routing patterns", source_id="docs-crawler")
results = ns.retrieve(text="What changed in Go 1.22?", top_k=5)
```

**TypeScript:**
```typescript
import { ContextDB } from "contextdb";

const db = new ContextDB("http://localhost:7701");
const ns = db.namespace("my-app", "general");
await ns.write({ content: "Go 1.22 added routing patterns", sourceId: "docs-crawler" });
const results = await ns.retrieve({ text: "What changed in Go 1.22?", topK: 5 });
```

Zero external dependencies for embedded mode. One `go get` and you're running.

## What makes it different

### Data model

**[Bi-temporal storage](docs/concepts/temporal.md)** -- Every node tracks `valid_time` (when the fact was true in the world) and `transaction_time` (when the system learned it). Query what the database knew on any date. *Typical vector DBs: single timestamp or none.*

```go
// What did we know about rate limits on June 1st?
results, _ := ns.Retrieve(ctx, client.RetrieveRequest{
    Text: "API rate limit", TopK: 1, AsOf: time.Date(2024, 6, 1, 0, 0, 0, 0, time.UTC),
})
```

**[Source credibility](docs/concepts/credibility.md)** -- Sources have Bayesian credibility (Beta distribution). The admission gate rejects low-credibility writes before they enter the graph. *Typical vector DBs: trust everything equally.*

```go
// Moderator writes are always admitted at full confidence
ns.LabelSource(ctx, "moderator:alice", []string{"moderator"})

// Flag a troll -- all future writes rejected at the gate
ns.LabelSource(ctx, "user:spammer", []string{"troll"})
```

**[Conflict detection](docs/concepts/conflict-detection.md)** -- Contradictions are identified at write time via semantic similarity + label overlap, then tracked as `contradicts` edges in the graph. [Example](docs/examples.md#belief-reconciliation-when-agents-disagree). *Typical vector DBs: no contradiction awareness.*

**[Credibility learning](docs/concepts/credibility.md)** -- Sources that produce validated claims gain trust; those that contradict reliable facts lose it. Updates are Bayesian -- uncertainty decreases with more observations. [Example](docs/examples.md#belief-system-channel-fact-tracker). *Typical vector DBs: static trust scores.*

**[Feedback APIs](docs/api/rest.md#feedback)** -- Go, REST, gRPC, and GraphQL clients can validate, refute, mark useful, or mark stale. Feedback updates node versions, utility, SM-2 recall metadata, and source credibility when available. *Typical vector DBs: external feedback tables.*

**[Memory decay](docs/concepts/memory-types.md)** -- Different knowledge decays at different rates. Episodic memories (half-life ~9h) fade quickly; procedural skills (half-life ~29d) persist. Background workers consolidate episodic memories into durable semantic knowledge. [Example](docs/examples.md#agent-memory-task-aware-retrieval). *Typical vector DBs: no decay model.*

### Retrieval

**[Hybrid retrieval](docs/architecture/read-path.md)** -- Fan out to vector ANN, graph walk, and session context simultaneously, then fuse with configurable weights. MMR diversity prevents near-duplicate results. [Example](docs/examples.md#rag-pipeline-document-retrieval). *Typical vector DBs: vector-only.*

**[Reranking](docs/architecture/read-path.md)** -- Optional LLM cross-encoder reranking after fusion. Falls back gracefully on LLM failure. *Typical vector DBs: no reranking.*

**[AI verification and ranking](docs/concepts/ai-verification-and-ranking.md)** -- End-to-end guide for acquisition dry-runs, source-constrained HTTP connectors, retries, receipts, reranking, explain-rank, and dashboard debugging. *Typical vector DBs: verification orchestration is external glue.*

**[Caller-supplied weights](docs/concepts/scoring.md)** -- Every query can tune the balance between similarity, confidence, recency, and utility. Or use namespace mode defaults. *Typical vector DBs: fixed ranking.*

```go
// Boost recency for a news-focused query
results, _ := ns.Retrieve(ctx, client.RetrieveRequest{
    Text: "latest updates", TopK: 10,
    ScoreParams: core.ScoreParams{SimilarityWeight: 0.3, RecencyWeight: 0.5, ConfidenceWeight: 0.1, UtilityWeight: 0.1},
})
```

**[Score breakdown](docs/api/rest.md#retrieve)** -- Retrieval responses expose the weighted contribution of similarity, confidence, recency, and utility, so ranking is explainable without re-deriving the scoring function. *Typical vector DBs: opaque score.*

**[Explain-rank](docs/api/rest.md#explain-rank)** -- Compare two nodes and see which score factors and support-chain evidence made one rank above the other. *Typical vector DBs: rank explanations require separate observability code.*

**[Query DSL](docs/api/dsl.md)** -- Two syntax tiers. Pipe syntax for the REPL (`search "x" | where confidence > 0.7 | top 5`). CQL for apps (`FIND "x" WHERE ... WEIGHT ... LIMIT 5`). Both compile to the same AST. [Example](docs/examples.md#query-dsl-pipe-syntax-and-cql). *Typical vector DBs: API-only.*

**[GraphQL API](docs/api/graphql.md)** -- `/graphql` exposes graph-shaped search, filters, sources, edges, score breakdowns, feedback mutations, narrative reports, and knowledge-gap queries. *Typical vector DBs: separate inspector tooling.*

**[Label filtering](docs/api/go-sdk.md)** -- Restrict retrieval to nodes carrying specific labels. Push-down to backend when supported. *Typical vector DBs: no label support.*

### Trust & epistemics

**[Belief reconciliation](docs/examples.md#belief-reconciliation-when-agents-disagree)** -- When agents disagree, get a structured diff: which claims conflict, the evidence chain for each side, the credibility gap. "Git diff for beliefs." *Typical vector DBs: no belief tracking.*

```go
diff, _ := retrieval.ComputeBeliefDiff(ctx, graph, "ops", nil)
// diff.Conflicts[0].ClaimA: "Deploy uses blue-green" (conf: 0.9, 3 supporters)
// diff.Conflicts[0].ClaimB: "Deploy uses canary" (conf: 0.7, 1 supporter)
```

**[Narrative retrieval](docs/examples.md#narrative-retrieval-explain-what-you-know)** -- "Walk me through what you know about X and why." Returns a structured report with citations, evidence chains, contradictions, and a confidence explanation. [Example](docs/examples.md#narrative-retrieval-explain-what-you-know). *Typical vector DBs: ranked list of chunks.*

**[Calibration pipeline](docs/examples.md#calibration-turning-confidence-into-probability)** -- Measure how well confidence predicts truth (Brier score, ECE). Correct it with Platt scaling or isotonic regression. A claim with 0.7 confidence should be true ~70% of the time. [Example](docs/examples.md#calibration-turning-confidence-into-probability). *Typical vector DBs: uncalibrated scores.*

**[Interference detection](docs/examples.md#interference-detection-protecting-established-knowledge)** -- A low-credibility source can't erode a well-established, well-cited claim. The contradiction is tracked, but the original claim's confidence is protected. [Example](docs/examples.md#interference-detection-protecting-established-knowledge). *Typical vector DBs: last-write-wins.*

**[Knowledge gap detection](docs/examples.md#knowledge-gaps-what-dont-i-know)** -- "What don't I know about X?" Detects sparse regions in the semantic space and suggests what information to acquire next. [Example](docs/examples.md#knowledge-gaps-what-dont-i-know). *Typical vector DBs: no gap awareness.*

### Operations

**[Retraction](docs/examples.md#cascade-retraction-when-a-source-claim-is-wrong)** -- Non-destructive "I take this back" that cascades through `derives_from` edges. The audit trail is preserved -- retraction markers, not deletion. [Example](docs/examples.md#cascade-retraction-when-a-source-claim-is-wrong). *Typical vector DBs: hard delete or nothing.*

**[GDPR erasure](docs/examples.md#gdpr-erasure-audit-trailed-right-to-be-forgotten)** -- Audit-trailed right-to-erasure across graph, vectors, KV cache, and event log. Retracts nodes, deletes embeddings, invalidates edges, preserves the audit shape. [Example](docs/examples.md#gdpr-erasure-audit-trailed-right-to-be-forgotten). *Typical vector DBs: manual deletion.*

**[Token-budgeted retrieval](docs/examples.md#multi-replica-postgres-with-token-budgeted-retrieval)** -- Pack retrieval results within a `max_tokens` context window using `RetrieveBudgeted`, returning exact token usage, omission count, and truncation status. *Typical vector DBs: manual chunk truncation in app code.*

**[Namespace modes](docs/concepts/namespaces.md)** -- `belief_system`, `agent_memory`, `general`, `procedural`. Each ships tuned defaults for scoring weights, decay rates, and compaction. Switch with one parameter. *Typical vector DBs: one-size-fits-all.*

**[Auto-embedding](docs/architecture/embedding.md)** -- Text automatically embedded via OpenAI, local, or custom providers with LRU cache. Send text, get vectors — or bring your own. *Typical vector DBs: bring your own vectors.*

**[Active recall](docs/concepts/sm2.md)** -- SM-2 spaced repetition boosts utility for memories that are successfully recalled. Background worker handles scheduling. [Example](docs/concepts/sm2.md#example). *Typical vector DBs: no recall model.*

**[Memory consolidation](docs/architecture/background-workers.md)** -- RAPTOR compaction clusters similar nodes and summarizes them. Episodic memories promote to durable semantic knowledge. *Typical vector DBs: no consolidation.*

**[RBAC](docs/concepts/rbac.md)** -- Token-based `tenant:permissions:secret` controlling read/write/admin per namespace. *Typical vector DBs: no access control.*

**[Snapshot/restore](docs/deployment/operations.md#snapshot-backup-and-restore)** -- NDJSON export and import per namespace through the Go client and `contextdb snapshot`, including dry-run restore validation. *Typical vector DBs: no portability.*

**[Backup runbook](docs/deployment/backup-runbook.md)** -- Scheduled NDJSON export, incremental `--since` deltas, presigned S3/GCS upload/download, checksummed manifest verification, dry-run restore preview, backup markers, and `contextdb doctor` readiness checks. *Typical vector DBs: backup confidence is usually left to external glue.*

**[Doctor](docs/deployment/operations.md#doctor)** -- `contextdb doctor` checks live REST health, version, feature, migration, backup marker, optional sample write/retrieve readiness, and opt-in local store consistency. *Typical vector DBs: health endpoints rarely expose API compatibility.*

**[Feedback events](docs/api/rest.md#feedback-events)** -- Feedback operations append durable audit events retrievable through Go, REST, and GraphQL. *Typical vector DBs: feedback auditing is an external table you build yourself.*

**[Source trust timeline](docs/api/rest.md#source-trust-timeline)** -- Source credibility changes can be inspected over time from durable feedback events, and review tasks can be emitted for credibility drops or repeated refutations. *Typical vector DBs: source trust history is outside the retrieval system.*

**[Claim review queue](docs/api/rest.md#claim-review-queue)** -- Refuted, stale, low-confidence, source anomaly, and contradictory claims become ranked review tasks with durable assignment, snooze, resolution, notes, and escalation metadata. *Typical vector DBs: review queues live in a separate moderation system.*

**[Knowledge acquisition planner](docs/api/rest.md#knowledge-acquisition-plan)** -- Gap reports and weak claims become prioritized research, crawl, and verification tasks; connector execution can dry-run or execute source-constrained search/crawler HTTP connectors with operator approval queues. *Typical vector DBs: acquisition planning is separate from retrieval.*

**[Admin UI](docs/api/rest.md#admin-ui)** -- Built-in Svelte 5 dashboard on the observe port with live SSE belief streams, API key management, ranking evaluation, score components, source-trust timelines, graph explorer, Pipe/CQL DSL workbench, and explain-rank comparison. *Typical vector DBs: external tooling.*

**[Reliability release tooling](docs/release-health.md)** -- CI-backed release health artifacts, Docker-backed Postgres 16 integration, race and durability lanes, Helm chart validation, OpenAPI and SDK parity tests, SPDX 2.3 SBOM + SLSA provenance attestations, and dry-run-first source quarantine. *Typical vector DBs: release confidence is assembled outside the database project.*

## Scoring function

```
score = w_sim * cosine(candidate, query) + w_conf * confidence + w_rec * exp(-alpha * age) + w_util * utility
```

All weights normalised at query time. Different namespace modes ship tuned defaults.

## Deployment modes

| Mode | Backend | Use case |
|:-----|:--------|:---------|
| **Embedded** | In-memory or BadgerDB + HNSW | Dev, testing, sidecars, CLIs, local MCP |
| **Standard** | Postgres + pgvector | Production single-node and shared-DB deployments |
| **Scaled** | Multi-node Postgres + lag-aware replicas + `LISTEN/NOTIFY` + HTTP vector index | High-throughput horizontal scale with lease-partitioned sharded workers |
| **Remote** | gRPC to contextdb server | Microservices, multi-language clients |

## Deployment

Run locally with embedded Badger storage, or deploy single-node Postgres standard mode using Docker Compose or the Helm chart in `deploy/helm/contextdb/`. Set `CONTEXTDB_URL` to your REST endpoint to use the normal REST and GraphQL APIs:

```bash
curl "$CONTEXTDB_URL/v1/ping"
curl -X POST "$CONTEXTDB_URL/graphql" \
  -H "Content-Type: application/json" \
  -d '{"query":"{ search(namespace:\"my-app\", query:\"status\") { totalCount } }"}'
```

## Quick start

```bash
# Go library
go get github.com/antiartificial/contextdb@latest

# Homebrew CLI (macOS / Linux)
brew install antiartificial/tap/contextdb

# Python / TypeScript SDKs
pip install contextdb
npm install contextdb
```

```bash
# Run the server (no external dependencies)
make run

# With Postgres
docker compose up --build

# Run all tests
make test

# Coverage
make cover-text

# Benchmarks
make bench               # Standardized LongMemEval, LoCoMo, and Contradiction-Stress suite
make bench-sourced       # Sourced retrieval, conflict resolution, and token-budget eval
make bench-adversarial   # Poisoning resistance and bi-temporal consistency
```

## Project layout

```
contextdb/
├── api/                     # OpenAPI 3.1 spec and gRPC proto definitions
├── cmd/contextdb/           # server and CLI entrypoint (serve, mcp, shell, doctor, snapshot, eval, worker, repair)
├── internal/
│   ├── core/                # Node, Edge, Source, ScoreParams, EntityAliasStore, GovernancePolicy
│   ├── store/               # GraphStore, VectorIndex, KVStore, EventLog, ReplicaLagAware, HTTPVectorIndex
│   │   ├── memory/          # in-process backend
│   │   ├── badger/          # BadgerDB + HNSW (optional int8) backend
│   │   ├── postgres/        # Postgres + pgvector + partitioned events backend
│   │   └── remote/          # gRPC remote store client
│   ├── embedding/           # auto-embedding (OpenAI, local, LRU cache)
│   ├── extract/             # LLM entity/relation extraction and document chunking
│   ├── ingest/              # admission gate, semantic/NLI conflict detection, credibility learning, recovery
│   ├── compact/             # RAPTOR compaction, sleep consolidation, SM-2 active recall, signed GDPR erasure
│   ├── dsl/                 # query languages (pipe syntax + CQL)
│   ├── retrieval/           # hybrid retrieval, BM25 lexical search, scoring, HTTP reranking, token budgets
│   ├── server/              # gRPC + REST + GraphQL + RBAC/OIDC + API keys + tenant quotas + LISTEN/NOTIFY bus
│   ├── mcp/                 # native MCP 2025-03-26 JSON-RPC server (Tools, Resources, Prompts)
│   ├── evalcorpus/          # external JSONL benchmark runner (LongMemEval-S, LoCoMo, custom corpora)
│   ├── outbound/            # dial-time SSRF blocker and URL allowlist enforcement
│   ├── doctor/              # health, readiness, migration, backup, and store-consistency verification
│   ├── admin/               # embedded Svelte 5 admin dashboard UI
│   ├── snapshot/            # lossless NDJSON export/import with incremental deltas and manifests
│   ├── namespace/           # mode presets
│   └── observe/             # Prometheus metrics, OTLP tracing, pprof, /healthz, /readyz
├── pkg/
│   ├── client/              # Go SDK (namespaces, branches, virtual views, governance, quotas)
│   └── advanced/            # Embedder and Query DSL public re-exports
├── sdk/
│   ├── python/              # Python SDK (sync + async + LangGraph/LlamaIndex/CrewAI/PydanticAI adapters)
│   └── typescript/          # TypeScript SDK (ESM + Vercel AI/OpenAI Agents adapters)
├── bench/
│   ├── suite_v18_test.go    # LongMemEval, LoCoMo, and Contradiction-Stress benchmark suite
│   ├── v1_sourced_eval_test.go # Sourced retrieval quality invariants
│   └── adversarial/         # poisoning resistance and bi-temporal consistency
├── deploy/
│   ├── grafana/             # Grafana SRE observability dashboard
│   └── helm/contextdb/      # Helm chart (Deployment, HPA, PDB, NetworkPolicy, ServiceMonitor, PrometheusRule)
└── docs/                    # Documentation (GitHub Pages)
```

## Related work

- [Zep / Graphiti](https://arxiv.org/abs/2501.13956) -- bi-temporal KG for agent memory
- [Hindsight](https://arxiv.org/abs/2512.12818) -- TEMPR multi-strategy retrieval
- [RAPTOR](https://arxiv.org/abs/2401.18059) -- hierarchical summarisation for compaction
- [A-MAC](https://arxiv.org/abs/2603.04549) -- adaptive memory admission control

## License

MIT
