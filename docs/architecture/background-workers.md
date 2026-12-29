---
title: Background Workers
---

# Background Workers

contextdb runs two optional background workers that improve memory quality over time: **memory consolidation** and **active recall**. Both are lifecycle-managed with `Start(ctx)` and `Stop()` methods.

## Memory consolidation

The consolidator converts ephemeral episodic memories into durable semantic knowledge, inspired by how biological memory systems work during sleep.

### How it works

```mermaid
flowchart TD
    A[Consolidation cycle] --> B[Scan namespace for<br/>episodic nodes older<br/>than AgeThreshold]
    B --> C[Group by label + topic]
    C --> D{Group frequency<br/>>= FrequencyThreshold?}
    D -->|No| E[Skip this cycle]
    D -->|Yes| F[Summarise group via LLM]
    F --> G[Create semantic node<br/>with summary content]
    G --> H[Create derived_from edges<br/>to source episodic nodes]
    H --> I[Index new vector]

    style A fill:#4a9eff,stroke:#333,color:#fff
    style G fill:#2ecc71,stroke:#333,color:#fff
    style H fill:#e67e22,stroke:#333,color:#fff
```

### Configuration

```go
cfg := compact.ConsolidationConfig{
    AgeThreshold:       24 * time.Hour,  // min age for episodic nodes
    FrequencyThreshold: 3,                // min group size for promotion
    Interval:           30 * time.Minute, // polling interval
    Namespaces:         []string{"my-app"},
}

consolidator := compact.NewConsolidator(graph, vecs, eventLog, llmProvider, cfg, logger)
consolidator.Start(ctx)
defer consolidator.Stop()
```

| Field | Type | Default | Description |
|:------|:-----|:--------|:------------|
| `AgeThreshold` | `time.Duration` | `24h` | Minimum age before episodic nodes are eligible |
| `FrequencyThreshold` | `int` | `3` | Minimum group size to trigger consolidation |
| `Interval` | `time.Duration` | `30m` | How often the consolidator runs |
| `Namespaces` | `[]string` | `[]` | Which namespaces to process (must be explicit) |

### LLM fallback

Without an LLM provider, the consolidator falls back to concatenating the episodic node contents. With an LLM, it produces a coherent summary that distills the key information.

### Derived-from edges

Each semantic node links back to its source episodic nodes via `derived_from` edges. This preserves provenance. You can always trace a consolidated memory back to the original observations.

---

## Active recall

The recall worker runs SM-2 spaced repetition over memories that carry recall metadata. On each cycle it scans configured namespaces for due memories (`NextReviewDate <= now`), evaluates retrieval quality against current node state, and updates each node's SM-2 easiness factor, interval, next review date, and utility score.

### How it works

```mermaid
flowchart TD
    A[Recall cycle] --> B[Scan namespace for nodes<br/>with NextReviewDate <= now]
    B --> C{Any due nodes?}
    C -->|No| D[Skip this cycle]
    C -->|Yes| E[Cap batch to<br/>MaxReviewsPerCycle]
    E --> F[Evaluate retrieval quality<br/>for each due node]
    F --> G[Apply SM-2 update:<br/>easiness, interval, next review]
    G --> H[Adjust node utility<br/>and persist updated node]

    style A fill:#4a9eff,stroke:#333,color:#fff
    style G fill:#2ecc71,stroke:#333,color:#fff
    style H fill:#16a085,stroke:#333,color:#fff
```

### Configuration

```go
cfg := compact.RecallConfig{
    Interval:           1 * time.Hour,
    MaxReviewsPerCycle: 20,
    Namespaces:         []string{"my-app"},
}

worker := compact.NewRecallWorker(graph, vecs, cfg, logger)
worker.Start(ctx)
defer worker.Stop()
```

| Field | Type | Default | Description |
|:------|:-----|:--------|:------------|
| `Interval` | `time.Duration` | `1h` | How often the recall cycle runs |
| `MaxReviewsPerCycle` | `int` | `20` | Maximum due memories reviewed per cycle |
| `Namespaces` | `[]string` | `[]` | Which namespaces to process (must be explicit) |

### Effect on retrieval

The utility score feeds into the composite scoring function:

```
score = w_sim * similarity + w_conf * confidence + w_rec * recency + w_util * utility
```

Nodes that are consistently retrievable (relevant to diverse queries) accumulate higher utility and rank higher in results. Nodes that are never retrieved gradually decay, making room for more useful information.

---

## Server-managed workers (`contextdb serve`)

You can run consolidation, SM-2 active recall, and RAPTOR compaction directly inside `contextdb serve` without embedding Go code:

```bash
contextdb serve \
  --workers-enabled \
  --worker-namespaces "my-app,ops" \
  --consolidation-interval 30m \
  --recall-interval 1h \
  --compaction-interval 5m
```

In multi-replica PostgreSQL deployments, `compact.Supervisor` acquires an exclusive per-`(worker, namespace)` advisory lease before each cycle so only one replica executes a given namespace pass at a time. Metrics (`contextdb_worker_cycles_total`, `contextdb_worker_errors_total`, `contextdb_worker_lease_skipped_total`, `contextdb_worker_cycle_duration_us`) are exported on `/metrics`.

## Worker lifecycle

Both workers follow the same pattern:

```go
worker.Start(ctx)  // launches background goroutine
// ... application runs ...
worker.Stop()      // signals shutdown and waits for completion
```

Workers respect context cancellation. When the parent context is cancelled, workers finish their current cycle and exit cleanly.
