---
title: Playground
---

# Playground

The hosted kitchen-sink playground is the separate [`antiartificial/context-kitchen-sink`](https://github.com/antiartificial/context-kitchen-sink) app. It is the interactive web playground for multi-source credibility, contradiction workflows, agent memory, auditor epistemics, Query DSL exploration, and live system checks.

This page is the companion CLI checklist for trying the same `v1.0.0` ContextDB features against a local server.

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

Add `"execute": true` only after reviewing the dry-run payload. Staged candidates stay outside the graph until approved in the **Operations** tab or via `POST /acquisition/review/candidates/{id}/approve`.

## Provider-backed connector server

```bash
OPENAI_API_KEY=... \
XAI_API_KEY=... \
ANTHROPIC_API_KEY=... \
CONTEXTDB_CONNECTOR_AUTH_TOKEN=connector-secret \
contextdb connectors serve \
  --addr 127.0.0.1:7780 \
  --providers openai,xai,anthropic \
  --allowed-domains docs.example.com,github.com
```

## Operator dashboard workflow

Use the embedded Admin UI on observe port `7702` for end-to-end inspection and operations:

1. Open `http://127.0.0.1:7702/admin/`.
2. Check **Metrics** for runtime health, ingest/retrieval rates, and P95 latency.
3. Open **Operations** to resolve review queue items, approve or reject acquisition candidates, reconcile pending recovery writes, or run time-travel queries.
4. Open **Belief Debugger** to search claims, inspect source trust timelines and contradiction paths, and trigger **Validate**, **Refute**, **Useful**, or **Stale** actions directly on a claim.
5. Open **Explain Rank** to compare score-factor deltas between two nodes.

## Release and docs verification

```bash
npm run docs:build
contextdb docs schema-catalog verify --report --annotations
contextdb doctor --url http://127.0.0.1:7701 --observe-url http://127.0.0.1:7702 --sample-write
```
