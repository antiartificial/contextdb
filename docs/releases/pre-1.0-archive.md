---
title: Pre-1.0 Release Archive
---

# Pre-1.0 Release Archive (`v0.1.0` - `v0.123.0`)

Before `v1.0.0`, ContextDB shipped iterative `v0.x` development slices establishing the core bitemporal graph-vector engine, epistemic scoring, BadgerDB and PostgreSQL backends, REST/gRPC/GraphQL surfaces, and the embedded Svelte Admin UI. Individual `v0.x` tags remain available in [GitHub Releases](https://github.com/antiartificial/contextdb/tags).

## Major Pre-1.0 Milestones

| Era | Releases | Capabilities Introduced |
|:----|:---------|:------------------------|
| Core Engine & Storage | `v0.1.0` - `v0.3.0` | Bi-temporal graph-vector model, Beta source credibility, conflict detection, embedded BadgerDB, PostgreSQL + migrations, REST, gRPC, GraphQL, score breakdowns, write deduplication, narrative reports, and knowledge gaps |
| Introspection & Epistemic Review | `v0.4.0` - `v0.15.0` | `/v1/version`, `/v1/features`, `/v1/migrations`, `contextdb doctor`, durable feedback event logs, source trust timelines, claim review queues, `explain-rank` with graph support-chain evidence, acquisition planner, and review workflow persistence |
| Snapshots, Repair & Ranking Eval | `v0.17.0` - `v0.61.0` | NDJSON `contextdb snapshot export/import/verify`, checksummed manifests, backup markers, `doctor --store-consistency`, `contextdb repair vector-index`, and `contextdb eval ranking` snapshots and historical diffs |
| Embedded Admin UI & Debugger | `v0.88.0` - `v0.104.0` | Embedded Svelte Admin UI at `/admin/`, belief debugger, graph-backed search, side-by-side `explain-rank` comparison, ranking evaluation dashboard, and epistemics visualizations |
| Acquisition & Reliability Hardening | `v0.105.0` - `v0.123.0` | Source-constrained acquisition execution and deferred candidate review, source quarantine workflow, central review worker, bearer token registry, recoverable write intents, and Docker-backed Postgres + race/soak CI lanes |
