---
title: REST API
---

# REST API

contextdb exposes a REST API on port **7701**.

## Endpoints

| Method | Path | Description |
|:-------|:-----|:------------|
| `POST` | `/v1/namespaces/{ns}/write` | Write a node |
| `POST` | `/v1/namespaces/{ns}/retrieve` | Retrieve nodes (supports optional `max_tokens` budget envelope) |
| `POST` | `/v1/namespaces/{ns}/query` | Execute a Pipe or CQL query string |
| `POST` | `/v1/namespaces/{ns}/rank/explain` | Explain ranking difference between two nodes |
| `GET` | `/v1/namespaces/{ns}/belief-diff` | Compute belief conflicts across active claims |
| `POST` | `/v1/namespaces/{ns}/gdpr/erase` | Scrub and retract matching nodes and vectors (admin) |
| `POST` | `/v1/namespaces/{ns}/ingest` | Ingest text (LLM extraction) |
| `GET` | `/v1/namespaces/{ns}/nodes/{id}` | Get a single node |
| `POST` | `/v1/namespaces/{ns}/sources/label` | Label a source |
| `GET` | `/v1/namespaces/{ns}/sources/{sourceID}/trust` | Source credibility timeline |
| `GET` | `/v1/namespaces/{ns}/review/queue` | Claim review queue |
| `GET` | `/v1/namespaces/{ns}/review/escalations` | Grouped review escalation digest |
| `GET` | `/v1/namespaces/{ns}/review/decisions` | Review workflow decision history |
| `POST` | `/v1/namespaces/{ns}/review/decisions` | Record review assignment, snooze, or resolution |
| `POST` | `/v1/namespaces/{ns}/nodes/{id}/validate` | Validate a claim |
| `POST` | `/v1/namespaces/{ns}/nodes/{id}/refute` | Refute a claim |
| `POST` | `/v1/namespaces/{ns}/nodes/{id}/useful` | Mark a memory useful |
| `POST` | `/v1/namespaces/{ns}/nodes/{id}/stale` | Mark a node stale |
| `POST` | `/v1/namespaces/{ns}/nodes/{id}/retract` | Retract a node with cascade support |
| `POST` | `/v1/namespaces/{ns}/nodes/{id}/retract-source` | Retract one source's assertion while keeping independent corroboration |
| `GET` | `/v1/namespaces/{ns}/feedback/events` | List feedback audit events |
| `GET` | `/v1/namespaces/{ns}/events/stream` | Live Server-Sent Events (SSE) belief mutation stream |
| `POST` | `/v1/namespaces/{ns}/branches/{branchID}/write` | Stage a claim on an isolated memory branch |
| `POST` | `/v1/namespaces/{ns}/branches/{branchID}/retrieve` | Retrieve merged base and branch claims |
| `GET` | `/v1/namespaces/{ns}/branches/{branchID}/diff` | Inspect branch staged claims, conflicts, and endorsements |
| `POST` | `/v1/namespaces/{ns}/branches/{branchID}/endorse` | Record a deduplicated peer agent endorsement |
| `POST` | `/v1/namespaces/{ns}/branches/{branchID}/promote` | Promote staged branch claims with quorum and conflict gates |
| `DELETE` | `/v1/namespaces/{ns}/branches/{branchID}` | Discard staged branch claims |
| `POST` | `/v1/views/retrieve` | Query a weighted cross-namespace virtual read view |
| `POST` | `/v1/namespaces/{ns}/consolidate` | Run episodic-to-semantic sleep consolidation |
| `POST` | `/v1/namespaces/{ns}/entities/aliases` | Register canonical entity aliases |
| `GET` | `/v1/namespaces/{ns}/entities/aliases` | List canonical entity aliases |
| `POST` | `/v1/namespaces/{ns}/ingest-document` | Chunk and ingest a document with citation spans |
| `GET` / `PUT` | `/v1/namespaces/{ns}/policy` | Read or update namespace TTL, PII, and ABAC governance policy (admin) |
| `GET` | `/v1/namespaces/{ns}/audit/verify` | Verify tamper-evident SHA-256 event hash chain |
| `GET` / `POST` | `/v1/namespaces/{ns}/calibration` (`/fit`) | Inspect or fit namespace Platt confidence calibration |
| `GET` | `/v1/namespaces/{ns}/nodes/{id}/narrative` | Explain a claim with evidence |
| `POST` | `/v1/namespaces/{ns}/gaps` | Detect knowledge gaps |
| `POST` | `/v1/namespaces/{ns}/acquisition/plan` | Plan research, crawl, verification, and refresh tasks |
| `POST` | `/v1/namespaces/{ns}/acquisition/execute` | Preview or execute configured search/crawler acquisition connectors |
| `GET` | `/v1/namespaces/{ns}/acquisition/receipts` | List acquisition connector execution receipts |
| `GET` | `/v1/namespaces/{ns}/acquisition/retry-candidates` | List unresolved failed acquisition connector attempts |
| `GET` | `/v1/namespaces/{ns}/acquisition/retry-recommendations` | List retry pacing recommendations for failed acquisition connector attempts |
| `GET` | `/v1/namespaces/{ns}/acquisition/review/candidates` | List staged acquisition review candidates (admin) |
| `POST` | `/v1/namespaces/{ns}/acquisition/review/candidates/{id}/{action}` | Approve or reject a staged acquisition candidate (admin) |
| `POST` | `/v1/namespaces/{ns}/review/worker/cycle` | Run one review worker cycle (admin) |
| `GET` | `/v1/namespaces/{ns}/review/worker/runs` | List persisted review worker runs (admin) |
| `GET` | `/v1/namespaces/{ns}/recovery/pending` | List pending cross-store write intents (admin) |
| `POST` | `/v1/namespaces/{ns}/recovery/reconcile` | Reconcile pending write intents (admin) |
| `GET` / `POST` | `/v1/admin/keys` (`/{id}/revoke`) | List, issue, or revoke dynamic tenant API keys (admin) |
| `GET` / `PUT` | `/v1/admin/tenants/{id}/quota` (`/usage`) | Manage per-tenant QPS/storage quotas and inspect metered usage (admin) |
| `POST` | `/v1/admin/kms/rotate` | Online tenant KMS DEK rotation (admin) |
| `GET` | `/v1/gdpr/public-keys` | Ed25519 JWKS public keys for verifying GDPR erasure certificates |
| `POST` | `/v1/gdpr/certificates/verify` | Verify a signed GDPR erasure certificate |
| `GET` | `/v1/stats` | Runtime statistics |
| `GET` | `/v1/backends` | Configured storage backend details |
| `GET` | `/v1/ping` | Health check |
| `GET` | `/v1/version` | Release, API, feature, and migration summary |
| `GET` | `/v1/features` | Supported feature list |
| `GET` | `/v1/migrations` | Embedded Postgres migration list |

## Authentication

Pass a Bearer token in the `Authorization` header. The token format is `tenant:permissions:secret`:

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/write \
  -H "Authorization: Bearer acme-corp:write:sk-secret" \
  -H "Content-Type: application/json" \
  -d '{"content": "...", "source_id": "..."}'
```

See [RBAC](../concepts/rbac) for details on the token format and permission model.

## Write

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/write \
  -H "Content-Type: application/json" \
  -d '{
    "mode": "general",
    "content": "Go 1.22 added routing patterns to net/http",
    "source_id": "docs-crawler",
    "labels": ["Claim"],
    "vector": [0.1, 0.2, 0.3],
    "confidence": 0.9
  }'
```

**Response:**
```json
{
  "node_id": "550e8400-e29b-41d4-a716-446655440000",
  "admitted": true
}
```

**Rejected write:**
```json
{
  "node_id": "00000000-0000-0000-0000-000000000000",
  "admitted": false,
  "reason": "source credibility below floor (< 0.05)"
}
```

**Write with conflict:**
```json
{
  "node_id": "550e8400-e29b-41d4-a716-446655440000",
  "admitted": true,
  "conflict_ids": ["660e8400-e29b-41d4-a716-446655440001"]
}
```

### Request fields

| Field | Type | Required | Description |
|:------|:-----|:---------|:------------|
| `mode` | string | No | Namespace mode: `general`, `belief_system`, `agent_memory`, `procedural` |
| `content` | string | Yes | Text content (auto-embedded if no vector provided and server has embedder) |
| `source_id` | string | Yes | External source identifier |
| `labels` | string[] | No | Node labels |
| `properties` | object | No | Arbitrary metadata |
| `vector` | float[] | No | Pre-computed embedding |
| `model_id` | string | No | Embedding model identifier |
| `confidence` | float | No | Confidence [0, 1] |
| `valid_from` | string | No | ISO 8601 timestamp |
| `mem_type` | string | No | Memory type: `episodic`, `semantic`, `procedural`, `working` |
| `dedup` | bool | No | Opt this write into content fingerprint deduplication |
| `skip_dedup` | bool | No | Bypass content fingerprint deduplication when the server default is enabled |

## Retrieve

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/retrieve \
  -H "Content-Type: application/json" \
  -d '{
    "vector": [0.1, 0.2, 0.3],
    "top_k": 5,
    "score_params": {
      "similarity_weight": 0.5,
      "confidence_weight": 0.3,
      "recency_weight": 0.15,
      "utility_weight": 0.05
    }
  }'
```

### Text-based query

Send `text` for namespace-scoped lexical search. If an embedder is configured, the server also searches by vector:

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/retrieve \
  -H "Content-Type: application/json" \
  -d '{
    "text": "What changed in Go 1.22?",
    "top_k": 5
  }'
```

### Label filtering

Filter results to nodes with all specified labels:

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/retrieve \
  -H "Content-Type: application/json" \
  -d '{
    "text": "routing patterns",
    "labels": ["Claim", "Verified"],
    "top_k": 10
  }'
```

**Response:**
```json
{
  "results": [
    {
      "id": "550e8400-e29b-41d4-a716-446655440000",
      "namespace": "my-app",
      "labels": ["Claim"],
      "properties": {"text": "Go 1.22 added routing patterns to net/http"},
      "score": 0.87,
      "similarity_score": 0.95,
      "confidence_score": 0.9,
      "recency_score": 0.72,
      "utility_score": 0.5,
      "score_breakdown": {
        "similarity": 0.38,
        "confidence": 0.27,
        "recency": 0.14,
        "utility": 0.05
      },
      "retrieval_source": "vector"
    }
  ]
}
```

Raw component fields (`similarity_score`, `confidence_score`, `recency_score`, `utility_score`) stay in the response for debugging. `score_breakdown` reports the weighted contribution of each component; the four values sum to `score`.

### Request fields

| Field | Type | Required | Description |
|:------|:-----|:---------|:------------|
| `vector` | float[] | For vector search | Query embedding |
| `vectors` | float[][] | For multi-vector | Multiple query embeddings fused |
| `text` | string | For text search | Auto-embedded server-side |
| `seed_ids` | string[] | For graph walk | Known relevant node IDs |
| `top_k` | int | No | Max results (default: 10) |
| `candidate_k` | int | No | Per-path candidate budget before fusion; default is at least 50 |
| `rerank_k` | int | No | Number of fused candidates sent to an optional reranker; default is all |
| `labels` | string[] | No | Filter to nodes with all specified labels |
| `score_params` | object | No | Override scoring weights |
| `as_of` | string | No | Legacy ISO 8601 valid-time anchor |
| `valid_at` | string | No | ISO 8601 valid-time anchor; overrides `as_of` |
| `known_at` | string | No | ISO 8601 transaction-time cutoff; defaults to now |
| `include_source_ids` | string[] | No | Keep results supported by a listed source |
| `exclude_source_ids` | string[] | No | Remove listed sources from the result evidence and ranking |
| `max_tokens` | int | No | Optional token budget; returns `token_budget`, `tokens_used`, `counting_method`, `omitted_count`, and `truncated` |

Exact mixed letter-and-number identifiers and quoted phrases are matched literally. Lexical candidates use the same valid time, knowledge time, label, source, and retraction filters as other retrieval paths. The current lexical backends scan visible node versions, so large namespaces need an indexed candidate path before relying on text-only queries at scale.

### Retract one source's assertion

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/nodes/NODE_UUID/retract-source \
  -H "Content-Type: application/json" \
  -d '{"source_id":"ledger","reason":"corrected"}'
```

The endpoint returns `204` on success. It writes a new node version without removing another source's corroboration. If the removed source was the last supporter, the node is retracted. An optional ISO 8601 `effective_at` sets the retraction time; omitted means now.

## Introspection

Use the introspection endpoints to confirm what a live server supports:

```bash
curl http://localhost:7701/v1/version
```

```json
{
  "version": "3.0.1",
  "api_version": "v1",
  "docs_version": "3.0.1",
  "compatibility": "v3.0.1 lean core (/v1 API compatible; pre-1.0 handoff/receipt/connector scaffolding retired)",
  "latest_migration": 8,
  "features": [
    {
      "name": "go-sdk",
      "status": "stable",
      "since": "v0.1.0",
      "description": "Embedded, standard Postgres, scaled, and remote Go client APIs."
    },
    {
      "name": "scaled-mode",
      "status": "stable",
      "since": "v2.0.0",
      "description": "Multi-node Scaled Mode with Postgres LISTEN/NOTIFY event fan-out, declarative partitioning, lag-aware read replicas, external HTTP vector index, and lease-partitioned workers."
    },
    {
      "name": "mcp-and-event-streams",
      "status": "stable",
      "since": "v1.2.0",
      "description": "Native MCP 2025-03-26 server (Tools, Resources, Prompts), SSE /events/stream, gRPC WatchEvents, and Python/TS agent adapters."
    },
    {
      "name": "tenant-quotas-and-corpus-eval",
      "status": "stable",
      "since": "v1.11.0",
      "description": "KV-backed per-tenant storage/QPS quotas, Grafana + PrometheusRule SRE pack, and external JSONL corpus evaluator."
    }
  ],
  "migrations": [
    { "version": 1, "name": "initial" },
    { "version": 8, "name": "partitioned_events_and_lag_monitor" }
  ],
  "recommended_docs": "/contextdb/",
  "release_notes_path": "/contextdb/releases/v3.0.1"
}
```

`/v1/features` returns only the feature list plus the server version. `/v1/migrations` returns the embedded migration list and latest migration version.

## Explain Rank

Compare two existing nodes under the namespace scoring model:

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/rank/explain \
  -H "Content-Type: application/json" \
  -d '{
    "mode": "belief_system",
    "node_id": "550e8400-e29b-41d4-a716-446655440000",
    "other_node_id": "660e8400-e29b-41d4-a716-446655440001",
    "vector": [0.1, 0.2, 0.3]
  }'
```

**Response:**

```json
{
  "winner_node_id": "550e8400-e29b-41d4-a716-446655440000",
  "loser_node_id": "660e8400-e29b-41d4-a716-446655440001",
  "margin": 0.22,
  "summary": "550e8400-e29b-41d4-a716-446655440000 ranks above 660e8400-e29b-41d4-a716-446655440001 by 0.2200 points; confidence contributes the largest difference.",
  "node": {
    "node_id": "550e8400-e29b-41d4-a716-446655440000",
    "score": 0.82,
    "evidence": {
      "compound_confidence": 0.68,
      "support_count": 1,
      "links": [
        {
          "node_id": "770e8400-e29b-41d4-a716-446655440002",
          "edge_id": "880e8400-e29b-41d4-a716-446655440003",
          "edge_weight": 0.8,
          "confidence": 0.9,
          "text": "Runbook confirms blue-green deployment"
        }
      ]
    }
  },
  "factors": [
    {
      "factor": "confidence",
      "node_contribution": 0.43,
      "other_contribution": 0.09,
      "delta": 0.34
    }
  ]
}
```

## Ingest Text

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/ingest \
  -H "Content-Type: application/json" \
  -d '{
    "mode": "general",
    "text": "Alice knows Go and Python. Bob specializes in Rust.",
    "source_id": "docs-crawler"
  }'
```

**Response:**
```json
{
  "nodes_written": 4,
  "edges_written": 3,
  "rejected": 0
}
```

## Get Node

```bash
curl http://localhost:7701/v1/namespaces/my-app/nodes/550e8400-e29b-41d4-a716-446655440000
```

## Label Source

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/sources/label \
  -H "Content-Type: application/json" \
  -d '{
    "mode": "belief_system",
    "external_id": "moderator:alice",
    "labels": ["moderator"]
  }'
```

**Response:**
```json
{"status": "ok"}
```

## Feedback

Feedback APIs update node confidence/utility and source credibility without deleting history.

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/nodes/550e8400-e29b-41d4-a716-446655440000/validate \
  -H "Content-Type: application/json" \
  -d '{"reason": "verified externally"}'
```

Available actions:

| Path suffix | Effect |
|:------------|:-------|
| `/validate` | Increases claim confidence and validates the asserting source |
| `/refute` | Sets claim confidence low and refutes the asserting source |
| `/useful` | Increases utility and updates SM-2 recall metadata |
| `/stale` | Decreases confidence and utility |

`/useful` accepts `quality` from 0 to 5. `/refute` and `/stale` accept an optional `reason`.

**Response:**

```json
{
  "node_id": "550e8400-e29b-41d4-a716-446655440000",
  "action": "validated",
  "confidence": 1,
  "utility": 1,
  "source_id": "docs-crawler",
  "source_credibility": 0.67,
  "reason": "verified externally"
}
```

## Feedback Events

Feedback operations append durable audit events. List them with:

```bash
curl "http://localhost:7701/v1/namespaces/my-app/feedback/events?after=2026-05-30T00:00:00Z"
```

**Response:**

```json
{
  "events": [
    {
      "event_id": "7ce69c7e-7f5b-4d23-86aa-a1b70f2fa111",
      "namespace": "my-app",
      "node_id": "550e8400-e29b-41d4-a716-446655440000",
      "node_version": 2,
      "action": "validated",
      "confidence": 1,
      "utility": 1,
      "source_id": "docs-crawler",
      "source_credibility": 0.67,
      "reason": "verified externally",
      "quality": 5,
      "tx_time": "2026-05-30T16:45:00Z"
    }
  ]
}
```

## Source Trust Timeline

Source trust timelines are derived from feedback events that changed source credibility:

```bash
curl "http://localhost:7701/v1/namespaces/my-app/sources/docs-crawler/trust?after=2026-05-30T00:00:00Z"
```

**Response:**

```json
{
  "source_id": "docs-crawler",
  "points": [
    {
      "source_id": "docs-crawler",
      "node_id": "550e8400-e29b-41d4-a716-446655440000",
      "action": "validated",
      "source_credibility": 0.67,
      "tx_time": "2026-05-30T16:45:00Z"
    }
  ]
}
```

## Claim Review Queue

The review queue derives ranked operator tasks from feedback events, low-confidence claims, and contradiction edges:

```bash
curl "http://localhost:7701/v1/namespaces/my-app/review/queue?after=2026-05-30T00:00:00Z&low_confidence_threshold=0.35&limit=20"
```

Query parameters:

| Parameter | Description |
|:----------|:------------|
| `after` | Optional RFC3339 timestamp for feedback-derived review items |
| `low_confidence_threshold` | Optional threshold for low-confidence claim tasks; defaults to `0.35` |
| `source_trust_threshold` | Optional latest source credibility threshold for source-trust anomaly tasks |
| `source_trust_drop_threshold` | Optional credibility drop threshold across the selected feedback window |
| `source_refutation_threshold` | Optional count threshold for repeated source refutations |
| `escalation_after_hours` | Optional age threshold that adds escalation metadata to overdue assigned, due snoozed, or high-priority source anomaly items |
| `source_anomaly_escalation_priority` | Optional priority threshold for escalating source-trust anomaly items; defaults to `0.9` when escalation is enabled |
| `type` | Optional comma-separated review item types, such as `low_confidence` or `source_trust_anomaly` |
| `source_id` | Optional source identifier filter |
| `status` | Optional workflow status filter; undecided items match `open` |
| `owner` | Optional workflow owner filter |
| `limit` | Optional maximum number of ranked tasks |
| `mode` | Optional namespace mode when opening the namespace |

**Response:**

```json
{
  "items": [
    {
      "id": "feedback:7ce69c7e-7f5b-4d23-86aa-a1b70f2fa111",
      "type": "refuted",
      "priority": 0.95,
      "reason": "operator disputed source",
      "node_id": "550e8400-e29b-41d4-a716-446655440000",
      "source_id": "docs-crawler",
      "action": "refuted",
      "created_at": "2026-05-30T16:45:00Z",
      "suggested_action": "review claim and decide whether to retract, supersede, or add counter-evidence",
      "confidence": 0.05,
      "status": "assigned",
      "owner": "alice",
      "decision": "needs_evidence",
      "note": "check source logs",
      "reviewed_at": "2026-05-30T17:10:00Z",
      "escalated": true,
      "escalation_level": "review_overdue",
      "escalation_reason": "assigned review has waited 72.0 hours",
      "escalation_age_hours": 72
    }
  ]
}
```

Source trust anomaly tasks use `type: "source_trust_anomaly"` and are derived from the same durable feedback events as the source trust timeline. They can be triggered by a configured credibility drop, a low latest credibility threshold, or repeated refutations:

```bash
curl "http://localhost:7701/v1/namespaces/my-app/review/queue?source_trust_drop_threshold=0.2&source_refutation_threshold=2"
```

Use filters to focus operational review views:

```bash
curl "http://localhost:7701/v1/namespaces/my-app/review/queue?type=source_trust_anomaly&source_id=docs-crawler&status=open"
curl "http://localhost:7701/v1/namespaces/my-app/review/queue?type=low_confidence&status=assigned&owner=alice"
```

Use the escalation digest when dashboards need a compact grouped summary instead of every item:

```bash
curl "http://localhost:7701/v1/namespaces/my-app/review/escalations?escalation_after_hours=72"
```

The digest uses the same query parameters as the queue endpoint and groups escalated items by owner, source, item type, and escalation level:

```json
{
  "digest": {
    "total_escalated": 2,
    "groups": [
      {
        "owner": "alice",
        "source_id": "docs-crawler",
        "type": "low_confidence",
        "escalation_level": "review_overdue",
        "count": 2,
        "max_priority": 1.42,
        "max_age_hours": 96,
        "review_ids": ["low_confidence:550e8400-e29b-41d4-a716-446655440000"]
      }
    ]
  }
}
```

Record workflow state for a derived review item with:

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/review/decisions \
  -H 'Content-Type: application/json' \
  -d '{
    "review_id": "low_confidence:550e8400-e29b-41d4-a716-446655440000",
    "status": "assigned",
    "owner": "alice",
    "decision": "needs_evidence",
    "note": "check source logs"
  }'
```

Supported statuses are `open`, `assigned`, `resolved`, and `snoozed`. Snoozed items require `recheck_at`; resolved items are hidden from the derived queue, and snoozed items are hidden until their re-check time.

List the append-only decision log with:

```bash
curl "http://localhost:7701/v1/namespaces/my-app/review/decisions?after=2026-05-30T00:00:00Z"
```

## Narrative Retrieval

```bash
curl http://localhost:7701/v1/namespaces/my-app/nodes/550e8400-e29b-41d4-a716-446655440000/narrative
```

Returns a structured explanation containing the target claim, summary, supporting evidence, contradictions, provenance, and confidence explanation.

## Knowledge Gaps

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/gaps \
  -H "Content-Type: application/json" \
  -d '{"top_k": 20, "min_gap_size": 0.5, "max_gaps": 10}'
```

Returns sparse semantic regions with nearest topics, centroid vectors, density, confidence, and temporal gap metadata.

## Knowledge Acquisition Plan

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/acquisition/plan \
  -H "Content-Type: application/json" \
  -d '{"budget": 5, "max_gaps": 3}'
```

Returns prioritized acquisition tasks derived from knowledge gaps, low-confidence claims, stale claims, and active contradictions.

**Response:**

```json
{
  "namespace": "my-app",
  "coverage_score": 0.72,
  "total_nodes": 42,
  "tasks": [
    {
      "id": "low_confidence:550e8400-e29b-41d4-a716-446655440000",
      "type": "low_confidence",
      "priority": 0.8,
      "description": "Low confidence claim needs supporting evidence: Deploys use manual copy rollout",
      "prompt": "Find independent evidence that validates or refutes the related claim, then apply feedback or ingest counter-evidence.",
      "related_node_ids": ["550e8400-e29b-41d4-a716-446655440000"]
    }
  ]
}
```

## Knowledge Acquisition Execution

Connector execution is dry-run by default. A dry run returns the exact connector calls, payload hashes, source constraints, and task queries that would be sent to configured `search` or `crawler` endpoints.

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/acquisition/execute \
  -H "Content-Type: application/json" \
  -d '{
    "budget": 2,
    "max_results": 3,
    "allowed_source_ids": ["docs/runbook"],
    "connectors": [
      {
        "id": "docs-search",
        "type": "search",
        "endpoint": "https://search.example.internal/contextdb",
        "allowed_source_ids": ["docs/runbook"],
        "default_labels": ["acquired", "connector:search"]
      }
    ]
  }'
```

Add `"execute": true` only after reviewing the dry-run plan. During execution, contextdb sends each connector a JSON body containing `task_id`, `task_type`, `query`, `prompt`, `allowed_source_ids`, `max_results`, `connector_id`, and `connector_type`. Connectors should return either an array of items or `{ "items": [...] }` where each item may include `title`, `url`, `snippet`, `content`, `source_id`, `labels`, `confidence`, and `metadata`. Returned items outside the request/connector source allow-list are ignored before writes.

Execution is single-attempt by default. Set `"max_attempts": 2` or higher to retry transient connector failures such as `408`, `429`, `502`, `503`, or `504`. Every executed attempt records an append-only receipt with payload and response hashes, status code, retryability, written node IDs, and the stable `X-ContextDB-Acquisition-Idempotency-Key` sent to the connector.

List acquisition execution receipts and retry guidance without sending new connector calls:

```bash
curl "http://localhost:7701/v1/namespaces/my-app/acquisition/receipts?after=2026-05-31T00:00:00Z"
curl "http://localhost:7701/v1/namespaces/my-app/acquisition/retry-candidates"
curl "http://localhost:7701/v1/namespaces/my-app/acquisition/retry-recommendations"
```

Retry candidates group failed receipts by task, connector, and payload hash, then drop groups that have a later success. Recommendations add `recommended_after`, `delay_seconds`, `ready`, and `reason` fields using capped exponential backoff.

**Dry-run response:**

```json
{
  "namespace": "my-app",
  "dry_run": true,
  "executed": false,
  "planned_at": "2026-05-31T17:00:00Z",
  "runs": [
    {
      "task_id": "low_confidence:550e8400-e29b-41d4-a716-446655440000",
      "task_type": "low_confidence",
      "connector_id": "docs-search",
      "connector_type": "search",
      "method": "POST",
      "target_url": "https://search.example.internal/contextdb",
      "query": "Low confidence claim needs supporting evidence: Deploys use manual copy rollout",
      "allowed_source_ids": ["docs/runbook"],
      "dry_run": true,
      "status": "planned",
      "payload_sha256": "..."
    }
  ],
  "summary": {
    "tasks": 1,
    "connector_runs": 1,
    "preview_items": 0,
    "written_nodes": 0,
    "errors": 0
  }
}
```

## Stats

```bash
curl http://localhost:7701/v1/stats
```

**Response:**
```json
{
  "Mode": "embedded",
  "RetrievalTotal": 142,
  "RetrievalErrors": 0,
  "IngestTotal": 500,
  "IngestAdmitted": 487,
  "IngestRejected": 13,
  "LatencyP50Us": 450.5,
  "LatencyP95Us": 1200.3,
  "LatencyMeanUs": 520.1
}
```

## Health Check

```bash
curl http://localhost:7701/v1/ping
```

**Response:**
```json
{"status": "ok"}
```

## Multi-tenancy

Pass `X-Tenant-ID` header to isolate data:

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/write \
  -H "X-Tenant-ID: acme-corp" \
  -H "Content-Type: application/json" \
  -d '{"content": "...", "source_id": "..."}'
```

Or use Bearer token prefix (recommended for production):

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/write \
  -H "Authorization: Bearer acme-corp:write:sk-secret" \
  -H "Content-Type: application/json" \
  -d '{"content": "...", "source_id": "..."}'
```

## Admin UI

The admin dashboard is served on the observe port (**7702**):

```bash
# Dashboard
open http://localhost:7702/admin/

# Admin stats API
curl http://localhost:7702/admin/api/stats

# Admin metrics API
curl http://localhost:7702/admin/api/metrics

# Ranking evaluation dashboard API
curl "http://localhost:7702/admin/api/ranking-eval?top_k=5"

# Belief debugger API
curl "http://localhost:7702/admin/api/belief?ns=my-app&id=NODE_UUID"

# Debugger search API
curl "http://localhost:7702/admin/api/search?ns=my-app&q=auth&limit=10"

# Debugger explain-rank compare API
curl -X POST http://localhost:7702/admin/api/explain-rank \
  -H 'content-type: application/json' \
  -d '{"namespace":"my-app","node_id":"NODE_UUID","other_node_id":"OTHER_NODE_UUID","text":"optional query"}'
```

The dashboard displays the representative ranking evaluation as a first-class workspace: MRR, pass/fail totals, category health, query-level top-k evidence, score component bars, and browser-loaded baseline deltas. It also includes health signals, ingest and retrieval rates, latency snapshots, raw metrics JSON, links to metrics and profiling endpoints, and a belief debugger for source, support, contradiction, provenance, confidence-history evidence, source-trust timelines, contradiction path summaries, graph/source context, and explain-rank comparison between two nodes. The UI is built as a Svelte app and embedded into the Go binary; after editing files under `internal/admin/ui`, run `npm run admin:build` before Go tests or release builds. The debugger search API scans recent valid graph nodes by text, labels, source ID, or node ID so operators can open an audit or compare ranking factors without first copying UUIDs from another tool.

## Observability

Metrics and health are on port **7702**:

```bash
# Prometheus metrics
curl http://localhost:7702/metrics

# pprof
curl http://localhost:7702/debug/pprof/

# Health
curl http://localhost:7702/healthz
```

## Review and recovery workflows

Admin-protected review and recovery routes require an `admin` role token when authentication is enabled. See [access control](../security/access-control) and the [Releases](../releases/) index.

| Method | Namespace-relative path | Behavior |
|:--|:--|:--|
| GET | `/acquisition/review/candidates` | List durable acquired evidence; candidates are outside the graph |
| POST | `/acquisition/review/candidates/{id}/approve` | Admit a reviewed candidate with stable write identity |
| POST | `/acquisition/review/candidates/{id}/reject` | Record rejection without admitting evidence |
| POST | `/review/worker/cycle` | Plan or execute one bounded central review cycle |
| GET | `/review/worker/runs` | Return structured, durable cycle summaries |
| GET | `/recovery/pending` | List pending write and feedback intents |
| POST | `/recovery/reconcile` | Preview pending work; `execute: true` explicitly replays it |

Prefix each path with `/v1/namespaces/{namespace}`. The existing acquisition `/execute` endpoint accepts `review_before_admission: true` to stage returned evidence instead of writing graph nodes. Candidate decisions accept optional `actor` and `note`. The worker accepts `execute` (default false), `limit` (maximum 100), `evaluator` (`rules` or server-configured `webhook`), and `allowed_actions`. No webhook URL or provider secret is accepted in request JSON.

`GET /v1/backends` reports effective graph, vector, KV, and event backends. It does not expose DSNs or paths. `persistent` on a remote client is not a statement about the target server's durability; inspect the target directly.

A write error can identify a durable pending operation. Inspect pending intents and reconcile them before resubmitting an ambiguous operation. Reconciliation stops on conflicting later state rather than overwriting it. Worker mutation failures remain assigned for manual inspection; use pending recovery, inspect history and the worker summary, then resolve the existing review decision. Do not blindly reopen and reapply uncertain feedback.
