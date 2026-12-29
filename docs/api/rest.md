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
| `POST` | `/v1/namespaces/{ns}/review/escalation-digests` | Record durable escalation digest snapshot |
| `GET` | `/v1/namespaces/{ns}/review/escalation-digests` | List durable escalation digest snapshots |
| `GET` | `/v1/namespaces/{ns}/review/handoffs` | Poll filtered review handoff snapshots |
| `POST` | `/v1/namespaces/{ns}/review/handoff-webhooks/plan` | Plan signed dry-run review handoff webhook deliveries |
| `POST` | `/v1/namespaces/{ns}/review/handoff-webhooks/deliver` | Execute opted-in review handoff webhook deliveries |
| `GET` | `/v1/namespaces/{ns}/review/handoff-webhooks/receipts` | List review handoff webhook delivery receipts |
| `GET` | `/v1/namespaces/{ns}/review/handoff-webhooks/retry-candidates` | List unresolved failed handoff webhook deliveries |
| `GET` | `/v1/namespaces/{ns}/review/handoff-webhooks/retry-recommendations` | List retry pacing recommendations for failed handoff webhook deliveries |
| `GET` | `/v1/namespaces/{ns}/review/handoff-webhooks/retry-fatigue` | Summarize unresolved retry pressure by target endpoint |
| `POST` | `/v1/namespaces/{ns}/review/handoff-webhooks/retry` | Retry one unresolved failed handoff webhook delivery |
| `GET` | `/v1/namespaces/{ns}/review/decisions` | Review workflow decision history |
| `POST` | `/v1/namespaces/{ns}/review/decisions` | Record review assignment, snooze, or resolution |
| `POST` | `/v1/namespaces/{ns}/nodes/{id}/validate` | Validate a claim |
| `POST` | `/v1/namespaces/{ns}/nodes/{id}/refute` | Refute a claim |
| `POST` | `/v1/namespaces/{ns}/nodes/{id}/useful` | Mark a memory useful |
| `POST` | `/v1/namespaces/{ns}/nodes/{id}/stale` | Mark a node stale |
| `GET` | `/v1/namespaces/{ns}/feedback/events` | List feedback audit events |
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
  "version": "1.0.0",
  "api_version": "v1",
  "docs_version": "1.0.0",
  "compatibility": "v1.0.0 stable semantic versioning",
  "latest_migration": 6,
  "features": [
    {
      "name": "feature-introspection",
      "status": "stable",
      "since": "v0.4.0",
      "description": "REST and GraphQL version, feature, and migration discovery endpoints."
    },
    {
      "name": "doctor-sample-write",
      "status": "stable",
      "since": "v0.4.1",
      "description": "Opt-in doctor write/retrieve probe for live REST deployments."
    },
    {
      "name": "doctor-store-consistency",
      "status": "stable",
      "since": "v0.49.0",
      "description": "Opt-in local doctor check samples graph nodes and reports vector rebuild candidates."
    },
    {
      "name": "doctor-kv-consistency",
      "status": "stable",
      "since": "v0.54.0",
      "description": "Opt-in doctor KV hot-key sampling reports missing cache refresh candidates."
    },
    {
      "name": "doctor-kv-derived-freshness",
      "status": "stable",
      "since": "v0.71.0",
      "description": "Opt-in doctor check verifies derived KV generated_at freshness with a max age."
    },
    {
      "name": "doctor-published-backup-freshness",
      "status": "stable",
      "since": "v0.57.0",
      "description": "Opt-in doctor check verifies published backup catalog freshness with a max age."
    },
    {
      "name": "doctor-published-backup-drift",
      "status": "stable",
      "since": "v0.62.0",
      "description": "Opt-in doctor check compares a local backup catalog index with published metadata."
    },
    {
      "name": "vector-index-repair",
      "status": "stable",
      "since": "v0.50.0",
      "description": "Dry-run-first CLI repair reindexes reviewed vector rebuild candidates from graph nodes."
    },
    {
      "name": "kv-cache-refresh-repair",
      "status": "stable",
      "since": "v0.59.0",
      "description": "Dry-run-first CLI repair refreshes reviewed KV hot-key cache values."
    },
    {
      "name": "kv-cache-derived-recent-nodes",
      "status": "stable",
      "since": "v0.63.0",
      "description": "KV cache repair can derive reviewed recent-node session context values from graph data."
    },
    {
      "name": "kv-cache-derivation-recipes",
      "status": "stable",
      "since": "v0.67.0",
      "description": "Docs include naming, review, and promotion recipes for derived recent-node KV values."
    },
    {
      "name": "feedback-event-log",
      "status": "stable",
      "since": "v0.5.0",
      "description": "Durable feedback audit events exposed through the Go SDK, REST, and GraphQL."
    },
    {
      "name": "source-trust-timeline",
      "status": "stable",
      "since": "v0.6.0",
      "description": "Source credibility timeline points derived from durable feedback events."
    },
    {
      "name": "claim-review-queue",
      "status": "stable",
      "since": "v0.7.0",
      "description": "Derived review tasks for refuted, stale, low-confidence, and contradictory claims."
    },
    {
      "name": "explain-rank",
      "status": "stable",
      "since": "v0.8.0",
      "description": "Compare two nodes and explain ranking differences with score component deltas."
    },
    {
      "name": "knowledge-acquisition-planner",
      "status": "stable",
      "since": "v0.9.0",
      "description": "Convert knowledge gaps and weak claims into prioritized source-backed acquisition tasks."
    },
    {
      "name": "acquisition-execution-connectors",
      "status": "stable",
      "since": "v0.105.0",
      "description": "Acquisition planner tasks can be previewed and executed through configured search or crawler connectors with source constraints."
    },
    {
      "name": "acquisition-provider-connectors",
      "status": "stable",
      "since": "v0.106.0",
      "description": "The connector server provides OpenAI, xAI, and Anthropic search/crawler adapters for acquisition execution."
    },
    {
      "name": "acquisition-connector-retry-receipts",
      "status": "stable",
      "since": "v0.107.0",
      "description": "Acquisition connector execution records append-only receipts, idempotency keys, retry classification, and retry guidance for transient failures."
    },
    {
      "name": "doctor-backup-readiness",
      "status": "stable",
      "since": "v0.10.0",
      "description": "Opt-in doctor check for recent backup marker evidence."
    },
    {
      "name": "explain-rank-graph-evidence",
      "status": "stable",
      "since": "v0.11.0",
      "description": "Support-chain evidence and compound confidence in rank explanations."
    },
    {
      "name": "release-health-page",
      "status": "stable",
      "since": "v0.11.2",
      "description": "Release gate summary for unit, docs, ranking, durability, API contract, and race/soak checks."
    },
    {
      "name": "review-workflow-persistence",
      "status": "stable",
      "since": "v0.12.0",
      "description": "Append-only review decisions for assignment, status, resolution notes, and re-check scheduling."
    },
    {
      "name": "source-trust-anomaly-alerts",
      "status": "stable",
      "since": "v0.13.0",
      "description": "Review queue tasks for source credibility drops, low trust thresholds, and repeated refutations."
    },
    {
      "name": "norn-registration-helper",
      "status": "stable",
      "since": "v0.14.0",
      "description": "CLI helper to generate and validate contextdb Norn manifest entries."
    },
    {
      "name": "review-queue-filters",
      "status": "stable",
      "since": "v0.15.0",
      "description": "Review queue filters for task type, source, workflow status, and owner across Go SDK, REST, and GraphQL."
    },
    {
      "name": "norn-live-drift-check",
      "status": "stable",
      "since": "v0.16.0",
      "description": "CLI drift check that compares the expected contextdb Norn manifest entry with the live Norn manifest."
    },
    {
      "name": "snapshot-backup-restore",
      "status": "stable",
      "since": "v0.17.0",
      "description": "Public snapshot export/import helpers and CLI backup/restore commands with dry-run validation."
    },
    {
      "name": "snapshot-restore-report",
      "status": "stable",
      "since": "v0.18.0",
      "description": "Snapshot dry-run and import reports summarize processed lines, records, vectors, and namespace overrides."
    },
    {
      "name": "snapshot-backup-marker",
      "status": "stable",
      "since": "v0.19.0",
      "description": "Snapshot export can write a backup marker after a successful backup for doctor readiness checks."
    },
    {
      "name": "snapshot-diff-preview",
      "status": "stable",
      "since": "v0.20.0",
      "description": "Snapshot restore reports include new, changed, and unchanged node counts for previewing imports."
    },
    {
      "name": "backup-runbook",
      "status": "stable",
      "since": "v0.21.0",
      "description": "Documented backup workflow for scheduled snapshot export, restore preview, marker checks, and Norn pairing."
    },
    {
      "name": "backup-artifact-manifest",
      "status": "stable",
      "since": "v0.22.0",
      "description": "Snapshot export can write a checksummed JSON sidecar with backup metadata and record counts."
    },
    {
      "name": "backup-manifest-verify",
      "status": "stable",
      "since": "v0.23.0",
      "description": "Snapshot verify checks a backup file against its artifact manifest checksum, size, and record counts."
    },
    {
      "name": "restore-rehearsal",
      "status": "stable",
      "since": "v0.24.0",
      "description": "Snapshot rehearse verifies a backup artifact and runs a dry-run restore report in one preflight command."
    },
    {
      "name": "restore-promotion-checklist",
      "status": "stable",
      "since": "v0.25.0",
      "description": "Snapshot rehearsal reports include promotion metadata and a recommended import command."
    },
    {
      "name": "restore-promotion-receipt",
      "status": "stable",
      "since": "v0.26.0",
      "description": "Snapshot import can write a JSON promotion receipt with operator note and import counts."
    },
    {
      "name": "promotion-receipt-verify",
      "status": "stable",
      "since": "v0.27.0",
      "description": "Snapshot receipt verification compares promotion receipts against artifact manifests."
    },
    {
      "name": "backup-lifecycle-bundle",
      "status": "stable",
      "since": "v0.28.0",
      "description": "Backup runbook includes a guarded lifecycle script for export, verify, rehearse, optional promote, receipt verify, and summary output."
    },
    {
      "name": "lifecycle-summary-verify",
      "status": "stable",
      "since": "v0.29.0",
      "description": "Snapshot lifecycle verification checks a lifecycle summary and its referenced backup, manifest, rehearsal, promotion, and receipt-check artifacts."
    },
    {
      "name": "lifecycle-retention-report",
      "status": "stable",
      "since": "v0.30.0",
      "description": "Snapshot lifecycle retention reports group backup bundles and mark newest artifacts to keep versus older pruneable bundles without deleting files."
    },
    {
      "name": "lifecycle-delete-plan",
      "status": "stable",
      "since": "v0.31.0",
      "description": "Snapshot lifecycle retention can emit a reviewed shell deletion plan for pruneable artifacts without deleting files."
    },
    {
      "name": "lifecycle-manifest-index",
      "status": "stable",
      "since": "v0.32.0",
      "description": "Snapshot lifecycle index writes a compact JSON catalog of backup bundles, retention decisions, artifact sizes, and hashes."
    },
    {
      "name": "lifecycle-index-verify",
      "status": "stable",
      "since": "v0.33.0",
      "description": "Snapshot lifecycle index verification re-checks indexed artifact existence, sizes, and hashes."
    },
    {
      "name": "lifecycle-index-diff",
      "status": "stable",
      "since": "v0.34.0",
      "description": "Snapshot lifecycle index diff compares backup catalogs across runs or hosts for bundle and artifact changes."
    },
    {
      "name": "norn-manifest-publish",
      "status": "stable",
      "since": "v0.35.0",
      "description": "Norn manifest publish validates a dry-run plan by default and can explicitly publish the service entry to a configured Norn endpoint."
    },
    {
      "name": "lifecycle-index-publish",
      "status": "stable",
      "since": "v0.36.0",
      "description": "Snapshot lifecycle index publish validates and optionally sends backup catalog metadata to a configured ops endpoint without uploading backup contents."
    },
    {
      "name": "lifecycle-index-publish-drift",
      "status": "stable",
      "since": "v0.47.0",
      "description": "Snapshot lifecycle index publish drift compares local backup catalog metadata with the published ops payload."
    },
    {
      "name": "lifecycle-index-publish-freshness",
      "status": "stable",
      "since": "v0.52.0",
      "description": "Snapshot lifecycle index publish freshness checks published backup catalog generated_at against a max age."
    },
    {
      "name": "ranking-eval-snapshots",
      "status": "stable",
      "since": "v0.48.0",
      "description": "Ranking eval snapshots emit JSON score-drift reports for the representative corpus."
    },
    {
      "name": "ranking-eval-markdown-recap",
      "status": "stable",
      "since": "v0.55.0",
      "description": "CLI ranking eval can emit a compact Markdown recap for release review."
    },
    {
      "name": "ranking-eval-historical-diff",
      "status": "stable",
      "since": "v0.56.0",
      "description": "CLI ranking eval can compare snapshots and emit rank and score movement summaries."
    },
    {
      "name": "ranking-eval-baseline-policy",
      "status": "stable",
      "since": "v0.61.0",
      "description": "CLI ranking eval writes and resolves versioned baseline artifacts for release comparison."
    },
    {
      "name": "ranking-eval-baseline-retention",
      "status": "stable",
      "since": "v0.64.0",
      "description": "CLI ranking eval can report retained and pruneable versioned baseline artifacts."
    },
    {
      "name": "ranking-eval-baseline-delete-script",
      "status": "stable",
      "since": "v0.68.0",
      "description": "CLI ranking eval can emit a reviewed shell deletion plan for pruneable baseline artifacts."
    },
    {
      "name": "review-escalation-rules",
      "status": "stable",
      "since": "v0.37.0",
      "description": "Review queue escalation metadata flags aged assigned or snoozed items and high-priority source anomaly tasks."
    },
    {
      "name": "review-escalation-digest",
      "status": "stable",
      "since": "v0.38.0",
      "description": "Review escalation digests summarize escalated queue items by owner, source, item type, and escalation level."
    },
    {
      "name": "review-escalation-digest-export",
      "status": "stable",
      "since": "v0.39.0",
      "description": "Review escalation digest export records durable digest snapshots for review handoffs."
    },
    {
      "name": "review-handoff-feed",
      "status": "stable",
      "since": "v0.40.0",
      "description": "Review handoff feeds expose saved escalation digest snapshots filtered by owner and escalation level."
    },
    {
      "name": "review-handoff-webhook-plan",
      "status": "stable",
      "since": "v0.41.0",
      "description": "Review handoff webhook plans produce signed dry-run delivery payloads for saved escalation handoffs."
    },
    {
      "name": "review-handoff-webhook-execution",
      "status": "stable",
      "since": "v0.42.0",
      "description": "Review handoff webhook execution sends opt-in handoff deliveries with timeout and response capture."
    },
    {
      "name": "review-handoff-delivery-receipts",
      "status": "stable",
      "since": "v0.43.0",
      "description": "Review handoff delivery receipts record append-only webhook delivery audit events."
    },
    {
      "name": "review-handoff-retry-candidates",
      "status": "stable",
      "since": "v0.44.0",
      "description": "Review handoff retry candidates group unresolved failed webhook delivery receipts without sending retries."
    },
    {
      "name": "review-handoff-retry-execution",
      "status": "stable",
      "since": "v0.45.0",
      "description": "Review handoff retry execution resends unresolved failed handoff deliveries with explicit operator control."
    },
    {
      "name": "review-handoff-retry-backoff",
      "status": "stable",
      "since": "v0.46.0",
      "description": "Review handoff retry backoff recommendations provide read-only pacing guidance from delivery receipt history."
    },
    {
      "name": "review-handoff-retry-fatigue",
      "status": "stable",
      "since": "v0.51.0",
      "description": "Review handoff retry fatigue groups unresolved retry pressure by target endpoint."
    },
    {
      "name": "review-handoff-retry-fatigue-markdown",
      "status": "stable",
      "since": "v0.53.0",
      "description": "Review handoff retry fatigue can be exported as Markdown incident handoff notes."
    },
    {
      "name": "review-handoff-retry-fatigue-owner-groups",
      "status": "stable",
      "since": "v0.58.0",
      "description": "Retry fatigue summaries include owner and escalation breakdowns for workload handoffs."
    },
    {
      "name": "review-handoff-retry-fatigue-filters",
      "status": "stable",
      "since": "v0.60.0",
      "description": "Retry fatigue summaries can be filtered by owner and escalation level."
    },
    {
      "name": "review-handoff-retry-fatigue-cookbook",
      "status": "stable",
      "since": "v0.65.0",
      "description": "Docs include owner and escalation lane recipes for retry fatigue handoffs."
    },
    {
      "name": "review-handoff-retry-fatigue-presets",
      "status": "stable",
      "since": "v0.69.0",
      "description": "Retry fatigue supports stable preset names for repeated owner and escalation lanes."
    },
    {
      "name": "doctor-published-backup-repair-hint",
      "status": "stable",
      "since": "v0.66.0",
      "description": "Published backup drift reports include a dry-run publish command hint."
    },
    {
      "name": "ranking-eval-baseline-retention-cookbook",
      "status": "stable",
      "since": "v0.72.0",
      "description": "Docs include keep-count and CI artifact recipes for ranking baseline retention."
    },
    {
      "name": "ranking-eval-baseline-artifact-manifest",
      "status": "stable",
      "since": "v0.76.0",
      "description": "CLI ranking eval retention can write a JSON artifact inventory with bytes and hashes."
    },
    {
      "name": "review-handoff-retry-fatigue-preset-discovery-docs",
      "status": "stable",
      "since": "v0.73.0",
      "description": "Docs include a compact retry fatigue preset table with expanded filters and handoff audiences."
    },
    {
      "name": "review-handoff-retry-fatigue-preset-examples",
      "status": "stable",
      "since": "v0.77.0",
      "description": "Retry fatigue preset metadata includes copyable REST and GraphQL filter examples."
    },
    {
      "name": "published-backup-repair-guard",
      "status": "stable",
      "since": "v0.70.0",
      "description": "Docs include safety checks before executing published backup catalog replacement."
    },
    {
      "name": "published-backup-repair-receipt",
      "status": "stable",
      "since": "v0.74.0",
      "description": "Executed lifecycle index publish writes can record a JSON repair receipt."
    },
    {
      "name": "published-backup-repair-receipt-verify",
      "status": "stable",
      "since": "v0.78.0",
      "description": "Lifecycle index publish receipts can be verified against the current local index payload."
    },
    {
      "name": "doctor-kv-derived-repair-hint",
      "status": "stable",
      "since": "v0.75.0",
      "description": "Derived KV freshness failures include a dry-run repair kv-cache command hint."
    },
    {
      "name": "kv-derived-repair-execution-recipe",
      "status": "stable",
      "since": "v0.79.0",
      "description": "Docs include a guarded stale derived KV refresh checklist from doctor hint to execute."
    },
    {
      "name": "ranking-baseline-artifact-manifest-verify",
      "status": "stable",
      "since": "v0.80.0",
      "description": "CLI verifies ranking baseline artifact manifest paths, byte sizes, and SHA-256 hashes."
    },
    {
      "name": "review-handoff-retry-fatigue-preset-docs-test",
      "status": "stable",
      "since": "v0.81.0",
      "description": "Tests verify retry fatigue cookbook preset rows stay aligned with SDK metadata."
    },
    {
      "name": "doctor-published-backup-receipt-verify",
      "status": "stable",
      "since": "v0.82.0",
      "description": "Doctor can verify published backup repair receipts against the local lifecycle index."
    },
    {
      "name": "kv-derived-refresh-receipt",
      "status": "stable",
      "since": "v0.83.0",
      "description": "Executed derived KV refreshes can write receipts with value hashes and doctor confirmation commands."
    },
    {
      "name": "doctor-backup-receipt-runbook-lane",
      "status": "stable",
      "since": "v0.95.0",
      "description": "Published backup repair docs include a doctor receipt closure lane from freshness and drift diagnosis through verified closeout."
    },
    {
      "name": "kv-derived-refresh-receipt-verify",
      "status": "stable",
      "since": "v0.96.0",
      "description": "Derived KV refresh receipts can be verified against embedded reports, doctor commands, and optional reviewed value files."
    },
    {
      "name": "doctor-backup-receipt-closure-artifact-bundle",
      "status": "stable",
      "since": "v0.98.0",
      "description": "Published backup repair docs define stable closure artifact filenames for incident handoff bundles."
    },
    {
      "name": "kv-derived-refresh-receipt-doctor-lane",
      "status": "stable",
      "since": "v0.99.0",
      "description": "Doctor can verify derived KV refresh receipts and optional reviewed value files in the combined health report."
    },
    {
      "name": "ranking-baseline-manifest-verify-markdown",
      "status": "stable",
      "since": "v0.84.0",
      "description": "Ranking baseline manifest verification can emit Markdown release summaries."
    },
    {
      "name": "ranking-baseline-manifest-failure-annotations",
      "status": "stable",
      "since": "v0.85.0",
      "description": "Ranking baseline manifest verification can emit CI annotation lines for artifact failures."
    },
    {
      "name": "ranking-baseline-annotation-fixture-docs",
      "status": "stable",
      "since": "v0.86.0",
      "description": "Docs include a GitHub Actions recipe for ranking baseline verification JSON, Markdown, and annotation artifacts."
    },
    {
      "name": "ranking-baseline-verification-bundle",
      "status": "stable",
      "since": "v0.87.0",
      "description": "Ranking baseline manifest verification can write JSON, Markdown, and annotation artifacts into a stable bundle directory."
    },
    {
      "name": "ranking-baseline-bundle-index-metadata",
      "status": "stable",
      "since": "v0.88.0",
      "description": "Ranking baseline verification bundles include an index JSON with artifact paths, byte sizes, hashes, and status."
    },
    {
      "name": "ranking-baseline-bundle-index-verify",
      "status": "stable",
      "since": "v0.90.0",
      "description": "Ranking baseline verification bundle indexes can be re-verified for artifact hashes and JSON report status consistency."
    },
    {
      "name": "review-handoff-retry-fatigue-preset-schema-fixture",
      "status": "stable",
      "since": "v0.94.0",
      "description": "Retry fatigue preset JSON shape is guarded by a shared schema fixture across SDK and REST tests."
    },
    {
      "name": "review-handoff-retry-fatigue-preset-schema-publication",
      "status": "stable",
      "since": "v0.97.0",
      "description": "Retry fatigue preset JSON schema is published with the docs site for dashboard and automation consumers."
    },
    {
      "name": "published-schema-catalog",
      "status": "stable",
      "since": "v0.100.0",
      "description": "Docs publish a schema catalog listing stable JSON contracts for dashboards and automation consumers."
    },
    {
      "name": "published-backup-closure-bundle-manifest",
      "status": "stable",
      "since": "v0.101.0",
      "description": "CLI can generate a hashed closure manifest for published backup repair evidence bundles."
    },
    {
      "name": "kv-refresh-receipt-fixtures",
      "status": "stable",
      "since": "v0.102.0",
      "description": "Docs publish passing and failing derived KV refresh receipt fixtures for integration and CI consumers."
    },
    {
      "name": "schema-catalog-drift-annotations",
      "status": "stable",
      "since": "v0.108.0",
      "description": "CLI can verify the public schema catalog and emit CI annotation lines for missing or mismatched schema artifacts."
    },
    {
      "name": "published-backup-closure-bundle-verify",
      "status": "stable",
      "since": "v0.108.0",
      "description": "Saved published backup closure manifests can be re-verified for artifact byte counts and SHA-256 hashes."
    },
    {
      "name": "source-quarantine-workflow",
      "status": "stable",
      "since": "v0.108.0",
      "description": "The Go SDK can dry-run and execute source quarantine label plans for repeatedly refuted or low-trust sources."
    },
    {
      "name": "ci-release-health-artifacts",
      "status": "stable",
      "since": "v0.108.0",
      "description": "CI emits machine-readable release health rows from test, build, durability, Postgres, and Docker job results."
    },
    {
      "name": "durability-ci-lanes",
      "status": "stable",
      "since": "v0.108.0",
      "description": "CI includes race-sensitive packages, concurrent soak coverage, and Docker-backed Postgres integration smoke tests."
    },
    {
      "name": "admin-observe-dashboard",
      "status": "stable",
      "since": "v0.88.0",
      "description": "The observe port serves the built-in admin dashboard at /admin/."
    },
    {
      "name": "admin-belief-debugger",
      "status": "stable",
      "since": "v0.88.0",
      "description": "The admin dashboard includes a belief debugger API and UI for source, support, contradiction, provenance, and confidence evidence."
    },
    {
      "name": "admin-debugger-search",
      "status": "stable",
      "since": "v0.89.0",
      "description": "The admin debugger can search recent valid nodes by text, label, source, or ID before opening an audit."
    },
    {
      "name": "admin-metrics-dashboard",
      "status": "stable",
      "since": "v0.91.0",
      "description": "The admin dashboard surfaces health, ingest, retrieval, latency, and raw metrics through /admin/api/metrics."
    },
    {
      "name": "admin-svelte-shell",
      "status": "stable",
      "since": "v0.92.0",
      "description": "The admin dashboard is built as an embedded Svelte app while preserving the /admin/ route and debugger APIs."
    },
    {
      "name": "admin-debugger-explain-rank",
      "status": "stable",
      "since": "v0.93.0",
      "description": "The admin debugger can compare two nodes with explain-rank factors from the Svelte dashboard."
    },
    {
      "name": "admin-ranking-eval-dashboard",
      "status": "stable",
      "since": "v0.103.0",
      "description": "The admin dashboard runs the representative ranking evaluation and surfaces MRR, pass/fail, category health, query evidence, score components, and baseline deltas."
    },
    {
      "name": "admin-epistemics-visualization",
      "status": "stable",
      "since": "v0.104.0",
      "description": "The admin belief debugger visualizes source trust timelines, confidence history, contradiction paths, and graph/source context."
    },
    {
      "name": "acquisition-execution-connectors",
      "status": "stable",
      "since": "v0.105.0",
      "description": "Acquisition planner tasks can be previewed and executed through configured search or crawler connectors with source constraints."
    },
    {
      "name": "acquisition-provider-connectors",
      "status": "stable",
      "since": "v0.106.0",
      "description": "The connector server provides OpenAI, xAI, and Anthropic search/crawler adapters for acquisition execution."
    },
    {
      "name": "acquisition-connector-retry-receipts",
      "status": "stable",
      "since": "v0.107.0",
      "description": "Acquisition connector execution records append-only receipts, idempotency keys, retry classification, and retry guidance for transient failures."
    },
    {
      "name": "schema-catalog-drift-annotations",
      "status": "stable",
      "since": "v0.108.0",
      "description": "CLI can verify the public schema catalog and emit CI annotation lines for missing or mismatched schema artifacts."
    },
    {
      "name": "published-backup-closure-bundle-verify",
      "status": "stable",
      "since": "v0.108.0",
      "description": "Saved published backup closure manifests can be re-verified for artifact byte counts and SHA-256 hashes."
    },
    {
      "name": "source-quarantine-workflow",
      "status": "stable",
      "since": "v0.108.0",
      "description": "The Go SDK can dry-run and execute source quarantine label plans for repeatedly refuted or low-trust sources."
    },
    {
      "name": "ci-release-health-artifacts",
      "status": "stable",
      "since": "v0.108.0",
      "description": "CI emits machine-readable release health rows from test, build, durability, Postgres, and Docker job results."
    },
    {
      "name": "durability-ci-lanes",
      "status": "stable",
      "since": "v0.108.0",
      "description": "CI includes race-sensitive packages, concurrent soak coverage, and Docker-backed Postgres integration smoke tests."
    }
  ],
  "migrations": [
    { "version": 1, "name": "initial" },
    { "version": 2, "name": "node_fingerprints" }
  ],
  "recommended_docs": "/contextdb/",
  "release_notes_path": "/contextdb/releases/v0.123.0"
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

Record a durable digest snapshot for handoffs:

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/review/escalation-digests \
  -H 'Content-Type: application/json' \
  -d '{
    "escalation_after_hours": 72,
    "note": "weekly review handoff"
  }'
```

List saved digest snapshots with:

```bash
curl "http://localhost:7701/v1/namespaces/my-app/review/escalation-digests"
```

Poll owner- or severity-specific handoffs with:

```bash
curl "http://localhost:7701/v1/namespaces/my-app/review/handoffs?owner=alice&escalation_level=review_overdue"
```

The handoff feed returns saved digest snapshots whose groups match the requested owner and escalation level.

Plan signed dry-run webhook deliveries for handoffs with:

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/review/handoff-webhooks/plan \
  -H 'Content-Type: application/json' \
  -d '{
    "owner": "alice",
    "escalation_level": "review_overdue",
    "target_url": "https://ops.example.test/contextdb/handoffs",
    "secret": "webhook-signing-secret"
  }'
```

The response includes `dry_run: true`, the JSON payload that would be posted, `payload_sha256`, a `sha256=` HMAC signature when `secret` is provided, and retry metadata. The endpoint does not send outbound requests.

Execute webhook deliveries with an explicit `execute: true` flag:

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/review/handoff-webhooks/deliver \
  -H 'Content-Type: application/json' \
  -d '{
    "owner": "alice",
    "escalation_level": "review_overdue",
    "target_url": "https://ops.example.test/contextdb/handoffs",
    "secret": "webhook-signing-secret",
    "execute": true,
    "timeout_ms": 5000
  }'
```

Execution sends one synchronous `POST` per matching saved handoff, captures `status_code`, `response_body`, and `error`, and does not schedule background retries.

List append-only delivery receipts with:

```bash
curl "http://localhost:7701/v1/namespaces/my-app/review/handoff-webhooks/receipts?after=2026-05-31T00:00:00Z"
```

Receipts keep durable audit evidence for executed deliveries: target URL, digest event ID, status code, payload hash, response hash, and error text.

List retry candidates without sending retries:

```bash
curl "http://localhost:7701/v1/namespaces/my-app/review/handoff-webhooks/retry-candidates"
```

Retry candidates group failed receipts by digest event and target URL, omit groups with a later success, and expose the last status, error, attempt count, and payload hash.

List retry pacing recommendations without sending retries:

```bash
curl "http://localhost:7701/v1/namespaces/my-app/review/handoff-webhooks/retry-recommendations"
```

Recommendations include the retry candidate fields plus `recommended_after`, `delay_seconds`, `ready`, and `reason`. The first failed attempt waits 60 seconds, later attempts use capped exponential backoff, and successful later receipts remove the recommendation.

Summarize repeated retry pressure by endpoint without sending retries:

```bash
curl "http://localhost:7701/v1/namespaces/my-app/review/handoff-webhooks/retry-fatigue"
```

The response groups unresolved retry recommendations by `target_url` and includes candidate count, total attempts, ready and waiting counts, owner counts, escalation-level counts, status-family counts, the latest failure detail for each endpoint, and stable `presets` metadata for repeated owner and escalation lanes. Each preset includes `example_rest_query` and `example_graphql` snippets so dashboards can show copyable filters. The preset JSON shape is guarded by the shared fixture at `testdata/fixtures/retry-fatigue-presets.schema.json`, published for docs consumers at [`/schemas/retry-fatigue-presets.schema.json`](/schemas/retry-fatigue-presets.schema.json), and listed in the schema catalog at [`/schemas/index.json`](/schemas/index.json).

Add `owner`, `escalation_level`, or `preset` query parameters when the handoff should focus on a specific workload owner, escalation class, or named lane.

Export the same fatigue view as Markdown for incident handoffs:

```bash
curl "http://localhost:7701/v1/namespaces/my-app/review/handoff-webhooks/retry-fatigue?format=markdown"
```

See the [retry fatigue cookbook](/deployment/retry-fatigue-cookbook) for common owner and escalation-lane filter combinations, including the built-in preset reference table.

Retry one unresolved failed delivery explicitly:

```bash
curl -X POST http://localhost:7701/v1/namespaces/my-app/review/handoff-webhooks/retry \
  -H 'Content-Type: application/json' \
  -d '{
    "digest_event_id": "550e8400-e29b-41d4-a716-446655440000",
    "target_url": "https://ops.example.test/contextdb/handoffs",
    "secret": "webhook-signing-secret",
    "execute": true,
    "timeout_ms": 5000
  }'
```

Retries require the digest event ID and target URL from a retry candidate. The resend is synchronous, requires `execute: true`, and records a new delivery receipt so later retry candidate queries drop the group after success.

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

### Provider Connector Server

contextdb also ships first-party provider adapters that speak the same connector contract. Start them separately from the main contextdb API:

```bash
OPENAI_API_KEY=... \
XAI_API_KEY=... \
ANTHROPIC_API_KEY=... \
contextdb connectors serve \
  --addr :7780 \
  --providers openai,xai,anthropic \
  --allowed-domains docs.example.com,github.com
```

The server exposes:

| Endpoint | Provider | Notes |
|:---------|:---------|:------|
| `POST /openai/search` | OpenAI | Uses the Responses API with web-search tooling |
| `POST /xai/search` | xAI | Uses the xAI Responses-compatible API with web-search tooling |
| `POST /anthropic/search` | Anthropic | Uses Messages with the web search tool |

Then point acquisition execution at the local adapter:

```json
{
  "budget": 2,
  "max_results": 3,
  "allowed_source_ids": ["openai:web"],
  "connectors": [
    {
      "id": "openai-web",
      "type": "search",
      "endpoint": "http://localhost:7780/openai/search",
      "allowed_source_ids": ["openai:web"],
      "default_labels": ["acquired", "provider:openai"]
    }
  ]
}
```

Provider defaults can be overridden with `CONTEXTDB_OPENAI_CONNECTOR_MODEL`, `CONTEXTDB_XAI_CONNECTOR_MODEL`, `CONTEXTDB_ANTHROPIC_CONNECTOR_MODEL`, `CONTEXTDB_OPENAI_BASE_URL`, `CONTEXTDB_XAI_BASE_URL`, and `CONTEXTDB_ANTHROPIC_BASE_URL`.
Provider domain allow/block lists are mutually exclusive; pass only one of `--allowed-domains` or `--blocked-domains` for a connector server process.

**Response:**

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

These endpoints ship in v0.123.0. See the [release recap](../releases/v0.123.0) and [access control](../security/access-control).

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
