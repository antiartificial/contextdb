---
title: Python SDK
---

# Python SDK

The Python SDK is a REST client for contextdb, located in `sdk/python/`.

## Installation

```bash
pip install contextdb
```

## Connection

```python
from contextdb import ContextDB

db = ContextDB("http://localhost:7701")
```

The client accepts an optional `timeout` parameter (default: 30 seconds):

```python
db = ContextDB("http://localhost:7701", timeout=60.0)
```

### Context manager

```python
with ContextDB("http://localhost:7701") as db:
    ns = db.namespace("my-app")
    # ...
# client is closed automatically
```

## Namespace

```python
ns = db.namespace("my-app", mode="general")
```

The `mode` parameter accepts: `general`, `belief_system`, `agent_memory`, `procedural`.

## Write

```python
result = ns.write(
    content="Go 1.22 added routing patterns to net/http",
    source_id="docs-crawler",
    labels=["Claim"],
    properties={"url": "https://go.dev/blog"},
    confidence=0.9,
)

print(result.node_id)    # UUID string
print(result.admitted)   # True/False
print(result.reason)     # rejection reason if not admitted
```

### WriteResult fields

| Field | Type | Description |
|:------|:-----|:------------|
| `node_id` | `str` | UUID of the written or conflicting node |
| `admitted` | `bool` | Whether the write was accepted |
| `reason` | `str` | Rejection reason (empty if admitted) |
| `conflict_ids` | `list[str]` | UUIDs of contradicting nodes |

## Retrieve

```python
# Vector-based query
results = ns.retrieve(vector=[0.1, 0.2, 0.3], top_k=5)

# Text-based query (lexical; also vector search if an embedder is configured)
results = ns.retrieve(text="What changed in Go 1.22?", top_k=5, candidate_k=40, rerank_k=12)

# With label filtering
results = ns.retrieve(
    text="routing patterns",
    labels=["Claim"],
    top_k=10,
)

# With custom score weights
from contextdb import ScoreParams

results = ns.retrieve(
    text="routing patterns",
    top_k=5,
    score_params=ScoreParams(
        similarity_weight=0.6,
        confidence_weight=0.2,
        recency_weight=0.1,
        utility_weight=0.1,
    ),
)

for r in results:
    print(f"{r.score:.2f} {r.properties.get('text')}")

# Token-budgeted retrieval envelope
envelope = ns.retrieve_budgeted(text="routing patterns", max_tokens=200)
print(envelope.tokens_used, envelope.omitted_count)

# Retract one source's support without removing other corroboration.
ns.retract_source_assertion("<node-uuid>", "ledger", reason="corrected")
```

### Result fields

| Field | Type | Description |
|:------|:-----|:------------|
| `id` | `str` | Node UUID |
| `namespace` | `str` | Namespace name |
| `labels` | `list[str]` | Node labels |
| `properties` | `dict[str, Any]` | Node properties (including `text` and `source_id`) |
| `score` | `float` | Composite score [0, 1] |
| `similarity_score` | `float` | Vector similarity component |
| `confidence_score` | `float` | Confidence component |
| `recency_score` | `float` | Recency component |
| `utility_score` | `float` | Utility component |
| `score_breakdown` | `ScoreBreakdown` | Weighted component contributions |
| `retrieval_source` | `str` | "vector", "graph", or "fused" |

## Ingest text

```python
result = ns.ingest_text(
    text="Alice knows Go and Python. Bob specializes in Rust.",
    source_id="docs-crawler",
)

print(result.nodes_written)   # 4
print(result.edges_written)   # 3
print(result.rejected)        # 0
```

## Label source

```python
ns.label_source("user:spammer", labels=["troll"])
ns.label_source("moderator:alice", labels=["moderator"])
```

## Acquisition execution

```python
from contextdb import AcquisitionConnector

preview = ns.acquisition_execution(
    connectors=[
        AcquisitionConnector(
            id="docs-search",
            type="search",
            endpoint="https://search.example.internal/contextdb",
            allowed_source_ids=["docs/runbook"],
            default_labels=["acquired"],
        )
    ],
    budget=2,
    max_results=3,
    allowed_source_ids=["docs/runbook"],
)

print(preview["dry_run"])  # True
```

Pass `execute=True` only after reviewing the dry-run connector calls. Execution writes returned connector items through the normal contextdb write path after source allow-list filtering.

## Health check

```python
db.ping()   # {"status": "ok"}
db.stats()  # server statistics dict
```

## Authentication

Pass a static Bearer token or dynamic API key via `token`, or pass a callable `token_provider` for short-lived OIDC JWTs:

```python
db = ContextDB("http://localhost:7701", token="acme-corp:write:sk-secret")
db_oidc = ContextDB("http://localhost:7701", token_provider=lambda: fetch_oidc_jwt())
```

## Branches, Virtual Views, Cognitive Workflows, and Adapters

Both `ContextDB` and `AsyncContextDB` expose staged branches, virtual read views, sleep consolidation, entity aliases, document chunking, governance policies, API keys, and framework adapters:

```python
# Weighted cross-namespace virtual read view
view_hits = db.retrieve_view(
    layers=[{"namespace": "my-app", "weight": 1.0}, {"namespace": "org-docs", "weight": 0.8}],
    text="deploy policy",
    max_tokens=200,
)

# Staged memory branch with quorum promotion
ns.branch_write("exp-1", content="Canary stage lasts 10 minutes", source_id="agent:sre", confidence=0.9)
ns.branch_endorse("exp-1", agent_id="agent:reviewer", note="confirmed in rollout spec")
ns.branch_promote("exp-1", required_quorum=1, actor="agent:release")

# Framework memory adapters (LangGraph, LlamaIndex, CrewAI, PydanticAI)
from contextdb.adapters import (
    ContextDBCrewAIMemory,
    ContextDBLangGraphStore,
    ContextDBLlamaIndexMemory,
    ContextDBLlamaIndexRetriever,
    ContextDBPydanticAIMemory,
)
```
