---
title: Playground
---

# Playground

The hosted kitchen-sink playground is the separate [`antiartificial/context-kitchen-sink`](https://github.com/antiartificial/context-kitchen-sink) app. It provides an interactive web workspace for multi-source credibility, contradiction workflows, agent memory, auditor epistemics, Query DSL exploration, staged branches, virtual views, sleep consolidation, canonical entity aliases, document chunking, and live system checks.

This page is the companion CLI checklist for exercising the same ContextDB `v3.0.1` capabilities against a local server.

## Start a local server

```bash
go run ./cmd/contextdb serve \
  --rest-addr 127.0.0.1:7701 \
  --observe-addr 127.0.0.1:7702
```

Open the embedded Admin UI:

```bash
open http://127.0.0.1:7702/admin/
```

When running with `--auth-tokens '["demo:admin:secret"]'`, paste `demo:admin:secret` into the **Bearer Token** bar at the top of `/admin/` and click **Apply**.

## Health, readiness, and introspection

```bash
curl http://127.0.0.1:7702/healthz
curl http://127.0.0.1:7702/readyz
curl http://127.0.0.1:7701/v1/ping
curl http://127.0.0.1:7701/v1/version
curl http://127.0.0.1:7701/v1/backends
curl http://127.0.0.1:7702/admin/api/metrics
```

## Write, retrieve, and token budgets

```bash
curl -X POST http://127.0.0.1:7701/v1/namespaces/playground/write \
  -H "Content-Type: application/json" \
  -d '{
    "content": "contextdb combines vector search, lexical matching, graph evidence, source trust, recency, and utility.",
    "source_id": "playground/docs",
    "labels": ["Claim", "Playground"],
    "confidence": 0.92
  }'

# Standard hybrid retrieve with custom weights
curl -X POST http://127.0.0.1:7701/v1/namespaces/playground/retrieve \
  -H "Content-Type: application/json" \
  -d '{
    "text": "How does contextdb rank knowledge?",
    "top_k": 5,
    "score_params": {
      "similarity_weight": 0.4,
      "confidence_weight": 0.35,
      "recency_weight": 0.15,
      "utility_weight": 0.1
    }
  }'

# Token-budgeted retrieval envelope (packs ranked hits into max_tokens)
curl -X POST http://127.0.0.1:7701/v1/namespaces/playground/retrieve \
  -H "Content-Type: application/json" \
  -d '{
    "text": "How does contextdb rank knowledge?",
    "top_k": 10,
    "max_tokens": 120
  }'
```

## Query DSL (Pipe syntax and CQL)

Execute Pipe or CQL queries directly through `/v1/namespaces/{ns}/query`:

```bash
# Pipe syntax
curl -X POST http://127.0.0.1:7701/v1/namespaces/playground/query \
  -H "Content-Type: application/json" \
  -d '{"query": "search \"rank knowledge\" | where confidence >= 0.7 | top 5"}'

# CQL syntax
curl -X POST http://127.0.0.1:7701/v1/namespaces/playground/query \
  -H "Content-Type: application/json" \
  -d '{"query": "FIND \"rank knowledge\" WHERE confidence >= 0.7 WEIGHT confidence=high LIMIT 5"}'
```

## Explain ranking and belief diff

Compare two nodes' ranking factors or inspect active conflicts across the namespace:

```bash
curl -X POST http://127.0.0.1:7701/v1/namespaces/playground/rank/explain \
  -H "Content-Type: application/json" \
  -d '{
    "node_id": "NODE_UUID",
    "other_node_id": "OTHER_NODE_UUID",
    "text": "How does contextdb rank knowledge?",
    "max_depth": 2
  }'

curl "http://127.0.0.1:7701/v1/namespaces/playground/belief-diff"
```

## Ranking evaluation

```bash
contextdb eval ranking --out ranking-eval.json --report
contextdb eval ranking --markdown-out ranking-eval.md
contextdb eval ranking --compare ranking-eval.json --diff-markdown
```

In the Admin UI, open **Ranking Evaluation**, choose a `Top K`, click **Run Eval**, and optionally load a previous `ranking-eval-v*.json` baseline for an in-browser delta.

## Knowledge acquisition dry-run

```bash
curl -X POST http://127.0.0.1:7701/v1/namespaces/playground/acquisition/plan \
  -H "Content-Type: application/json" \
  -d '{"budget": 5, "max_gaps": 3}'

curl -X POST http://127.0.0.1:7701/v1/namespaces/playground/acquisition/execute \
  -H "Content-Type: application/json" \
  -d '{
    "budget": 2,
    "max_results": 3,
    "review_before_admission": true,
    "allowed_source_ids": ["playground/docs"],
    "connectors": [
      {
        "id": "local-search-preview",
        "type": "search",
        "endpoint": "https://search.example.internal/contextdb",
        "allowed_source_ids": ["playground/docs"],
        "default_labels": ["acquired", "playground"]
      }
    ]
  }'
```

Add `"execute": true` only after reviewing the dry-run payload. Staged candidates stay outside the graph until approved in the **Operations** tab or via `POST /v1/namespaces/{ns}/acquisition/review/candidates/{id}/approve`.

## Staged branches, virtual views, and cognitive workflows

Stage a speculative claim on a branch, collect a peer endorsement, and promote it with quorum enforcement:

```bash
curl -X POST http://127.0.0.1:7701/v1/namespaces/playground/branches/exp-rollout/write \
  -H "Content-Type: application/json" \
  -d '{"content": "Blue-green cutover completes within 30 seconds.", "source_id": "agent:sre", "confidence": 0.9}'

curl -X POST http://127.0.0.1:7701/v1/namespaces/playground/branches/exp-rollout/endorse \
  -H "Content-Type: application/json" \
  -d '{"agent_id": "agent:verifier", "note": "verified in staging logs"}'

curl -X POST http://127.0.0.1:7701/v1/namespaces/playground/branches/exp-rollout/promote \
  -H "Content-Type: application/json" \
  -d '{"required_quorum": 1, "actor": "agent:release"}'
```

Query across multiple namespaces with per-layer priority weights:

```bash
curl -X POST http://127.0.0.1:7701/v1/views/retrieve \
  -H "Content-Type: application/json" \
  -d '{
    "layers": [
      {"namespace": "playground", "weight": 1.0},
      {"namespace": "org-policies", "weight": 0.8}
    ],
    "text": "cutover window",
    "top_k": 5,
    "max_tokens": 160
  }'
```

Register canonical entity aliases, ingest a structured document with citation spans, and run sleep consolidation:

```bash
curl -X POST http://127.0.0.1:7701/v1/namespaces/playground/entities/aliases \
  -H "Content-Type: application/json" \
  -d '{"canonical": "entity:alice-vance", "aliases": ["Dr. A. Vance", "alice@vance.med"]}'

curl -X POST http://127.0.0.1:7701/v1/namespaces/playground/ingest-document \
  -H "Content-Type: application/json" \
  -d '{
    "document_id": "runbook-01",
    "source_id": "playground/runbook",
    "text": "# Cutover Policy\n\nDr. A. Vance approved the 30-second blue-green drain timeout.\n\n## Rollback\n\nSwitch traffic back immediately if error rate exceeds 1%."
  }'

curl -X POST http://127.0.0.1:7701/v1/namespaces/playground/consolidate \
  -H "Content-Type: application/json" \
  -d '{"min_cluster_size": 2, "similarity_threshold": 0.75, "dry_run": true}'
```

## Interactive CLI shell and MCP server

Explore Pipe/CQL queries, conflicts, governance policies, and SHA-256 audit chains interactively, or start the MCP `2025-03-26` server:

```bash
contextdb shell --data-dir /tmp/contextdb-playground --namespace playground
contextdb mcp serve --url http://127.0.0.1:7701
```

## Operator dashboard workflow

Use the embedded Admin UI on observe port `7702` for end-to-end inspection and operations:

1. Open `http://127.0.0.1:7702/admin/`.
2. Check **Metrics** and the live **Event Stream** for runtime health, ingest/retrieval rates, and P95 latency.
3. Open **Operations** and **API Keys** to resolve review queue items, approve or reject acquisition candidates, manage source quarantine, or issue/revoke tenant API keys.
4. Open **Belief Debugger**, **Graph Explorer**, or **DSL Workbench** to inspect source trust timelines, contradiction paths, and Pipe/CQL queries.
5. Open **Explain Rank** to compare score-factor deltas between two nodes.

## Corpus evaluation, docs build, and health verification

```bash
npm run docs:build
contextdb eval corpus --in ./testdata/sample_corpus.jsonl --top-k 5 --min-top1 1.0
contextdb doctor --url http://127.0.0.1:7701 --observe-url http://127.0.0.1:7702 --sample-write
```
