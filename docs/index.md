---
layout: home
hero:
  name: contextdb
  text: The epistemics layer for AI systems
  tagline: Memory that knows what it knows, what it doesn't, and why it believes what it does.
  actions:
    - theme: brand
      text: Get Started
      link: /quick-start
    - theme: alt
      text: Playground
      link: /playground
    - theme: alt
      text: View on GitHub
      link: https://github.com/antiartificial/contextdb
features:
  - icon: <i class="fa-solid fa-clock-rotate-left"></i>
    title: Facts expire
    details: Bi-temporal storage tracks when facts were true and when the system learned them. Point-in-time queries are first-class.
  - icon: <i class="fa-solid fa-shield-halved"></i>
    title: Sources lie
    details: Bayesian credibility tracking with an admission gate. Sources earn or lose trust based on how their claims hold up.
  - icon: <i class="fa-solid fa-hourglass-half"></i>
    title: Memory decays
    details: Episodic memories fade in hours. Procedural skills persist for months. Background workers consolidate knowledge automatically.
  - icon: <i class="fa-solid fa-code-compare"></i>
    title: Contradictions happen
    details: Conflicting claims detected at write time, tracked as graph edges, and scored during retrieval. The system knows what it disagrees about.
---

::: tip Current release
contextdb `v1.0.0` provides a stable API contract across Go, REST `/v1`, GraphQL, JSON-over-gRPC, Python, and TypeScript ESM with embedded BadgerDB and PostgreSQL + pgvector backends.
:::

<div class="stat-row">
  <div class="stat-box">
    <span class="stat-value">4</span>
    <span class="stat-label">time dimensions</span>
  </div>
  <div class="stat-box">
    <span class="stat-value">4</span>
    <span class="stat-label">score components</span>
  </div>
  <div class="stat-box">
    <span class="stat-value">4</span>
    <span class="stat-label">namespace modes</span>
  </div>
  <div class="stat-box">
    <span class="stat-value">3</span>
    <span class="stat-label">supported runtime modes</span>
  </div>
</div>

---

## Five lines to a working database

Zero external dependencies. No Docker. No config files. One `go get` and you're running. Auto-embedding lets you skip the vector. Just send text.

::: code-group
```go [Go]
db := client.MustOpen(client.Options{})
defer db.Close()

ns := db.Namespace("my-app", advanced.ModeGeneral)
ns.Write(ctx, client.WriteRequest{
    Content:  "Go 1.22 added routing patterns to net/http",
    SourceID: "docs-crawler",
})
results, _ := ns.Retrieve(ctx, client.RetrieveRequest{
    Text: "What changed in Go 1.22?", TopK: 5,
})
```

```python [Python]
from contextdb import ContextDB

db = ContextDB("http://localhost:7701")
ns = db.namespace("my-app", mode="general")
ns.write(content="Go 1.22 added routing patterns", source_id="docs-crawler")
results = ns.retrieve(text="What changed in Go 1.22?", top_k=5)
```

```typescript [TypeScript]
import { ContextDB } from "contextdb";

const db = new ContextDB("http://localhost:7701");
const ns = db.namespace("my-app", "general");
await ns.write({ content: "Go 1.22 added routing patterns", sourceId: "docs-crawler" });
const results = await ns.retrieve({ text: "What changed in Go 1.22?", topK: 5 });
```

```bash [curl]
# Write
curl -X POST http://localhost:7701/v1/namespaces/my-app/write \
  -H "Content-Type: application/json" \
  -d '{"content": "Go 1.22 added routing patterns", "source_id": "docs-crawler"}'

# Retrieve
curl -X POST http://localhost:7701/v1/namespaces/my-app/retrieve \
  -H "Content-Type: application/json" \
  -d '{"text": "What changed in Go 1.22?", "top_k": 5}'
```
:::

## Architecture at a glance

```mermaid
graph LR
    subgraph Client SDKs
        GO[Go SDK]
        PY[Python SDK]
        TS[TypeScript SDK]
    end

    subgraph Server & Security
        AUTH[Bearer RBAC + Tenant Isolation]
        GRPC[gRPC :7700]
        REST[REST + GraphQL :7701]
        OBS[Observe + Admin UI :7702]
        SSRF[Outbound SSRF Guard]
    end

    subgraph Core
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

## The scoring function

Every retrieval result is scored by a weighted combination of four dimensions:

```
score = w_sim  * cosine_similarity(candidate, query)
      + w_conf * confidence
      + w_rec  * exp(-alpha * age_hours)
      + w_util * utility_feedback
```

All weights are normalised at query time. You supply `alpha` (decay rate) and the four weights, or use namespace mode defaults.

## Deployment modes

| Mode | Backend | Use case |
|:-----|:--------|:---------|
| **Embedded** | In-memory or BadgerDB | Development, testing, sidecars, CLIs |
| **Standard** | Postgres + pgvector | Production single-node and multi-replica deployments |
| **Remote** | gRPC to contextdb server | Microservices, multi-language clients |

## Namespace modes

| Mode | Best for | Key weight |
|:-----|:---------|:-----------|
| `belief_system` | Fact tracking, poisoning resistance | confidence |
| `agent_memory` | Agentic workflows with task feedback | utility + recency |
| `general` | Balanced RAG, document retrieval | similarity |
| `procedural` | Skill and workflow storage | confidence, slow decay |

## Key features

| Feature | Description |
|:--------|:------------|
| [Auto-embedding](architecture/embedding) | Text automatically embedded via OpenAI, local, or custom providers with LRU cache |
| [Conflict detection](concepts/conflict-detection) | Near-duplicate scan, contradiction tracking, `contradicts` edges |
| [Credibility learning](concepts/credibility) | Bayesian source trust updates based on validation/refutation |
| [Reranking](architecture/read-path) | Optional LLM cross-encoder reranking after fusion |
| [AI verification and ranking](concepts/ai-verification-and-ranking) | End-to-end guide for acquisition dry-runs, provider connectors, retries, receipts, reranking, explain-rank, and dashboard debugging |
| [Score breakdown](api/rest#retrieve) | Weighted similarity, confidence, recency, and utility contributions per result |
| [Explain-rank](api/rest#explain-rank) | Compare two nodes and inspect factor deltas that explain the ranking difference |
| [GraphQL API](api/graphql) | Graph-shaped search, filters, edges, sources, feedback mutations, narratives, and gaps |
| [Label filtering](api/go-sdk) | Filter retrieval by node labels |
| [Feedback APIs](api/rest#feedback) | Validate, refute, mark useful, and mark stale across SDK, REST, gRPC, and GraphQL |
| [Claim review queue](api/rest#claim-review-queue) | Ranked operator tasks with durable workflow decisions and escalation metadata |
| [Background workers](architecture/background-workers) | Memory consolidation and active recall |
| [RBAC](concepts/rbac) | Token-based read/write/admin permissions per tenant |
| [Snapshot/restore](api/go-sdk#export--import) | NDJSON namespace export and import |
| [Backup runbook](deployment/backup-runbook) | Scheduled export, artifact manifest verification, restore rehearsal, promotion receipts, receipt verification, lifecycle summary verification, retention reporting, delete-plan output, manifest indexes, verification, diffs, metadata publish, backup marker, and doctor verification |
| [Python SDK](api/python-sdk) | Sync and async REST client for Python applications |
| [TypeScript SDK](api/typescript-sdk) | ESM REST client for TypeScript/Node.js applications |
| [Benchmarks](benchmarks) | MTEB, adversarial, LongMemEval, sourced evals, fitness suite |
| [Admin UI](api/rest#admin-ui) | Metrics, operations workflows, ranking evaluation, and belief debugger on observe port |

## Epistemics layer

Features that make AI memory auditable and trustworthy:

| Feature | Description |
|:--------|:------------|
| [Belief reconciliation](concepts/epistemics#belief-reconciliation) | Structured disagreements between agents with evidence chains |
| [Narrative retrieval](concepts/epistemics#narrative-retrieval) | "Walk me through what you know about X and why" with full citations |
| [Knowledge gap detection](concepts/epistemics#knowledge-gap-detection) | "What don't I know?" Sparse region detection with acquisition suggestions |
| [Knowledge acquisition planner](api/rest#knowledge-acquisition-plan) | Prioritized research, crawl, verification, and refresh tasks from gaps and weak claims, with dry-run-first connector execution and provider adapters |
| [Calibration](concepts/epistemics#calibration) | Brier score, ECE, Platt scaling. Confidence becomes calibrated probability |
| [GDPR erasure](concepts/epistemics#gdpr-erasure) | Audit-trailed right-to-erasure across graph, vectors, KV, and event log |
| [Interference detection](concepts/epistemics#interference-detection) | Low-credibility sources can't erode well-established claims |
| [Token-budgeted retrieval](examples#multi-replica-postgres-with-token-budgeted-retrieval) | Pack top results within a `max_tokens` context window with exact token accounting |
| [Cascade retraction](examples#cascade-retraction-when-a-source-claim-is-wrong) | Non-destructive "I take this back" that cascades through derived claims |
| [Active learning](concepts/epistemics#active-learning) | System recommends what information to acquire next |
| [Query DSL](api/dsl) | Pipe syntax and CQL with temporal, graph, and weight clauses |

---

Built with Go. No CGO. Single binary. Scratch Docker image.
