---
title: Feature Matrix
---

# Feature Matrix

This matrix is the implementation contract for the current codebase. "Introduced" tracks the release where a public capability first became a documented surface.

| Area | Status | Introduced | Tags | Evidence |
|:-----|:-------|:-----------|:-----|:---------|
| Embedded mode | Implemented | v0.1 | `runtime` | `client.ModeEmbedded`, memory stores, BadgerDB persistence + lexical + HNSW (int8 option) |
| Standard mode | Implemented | v0.1 | `runtime` | Postgres graph/KV/event/pgvector stores and migrations `001`-`008` |
| Remote mode | Implemented | v0.1 | `runtime` | JSON-over-gRPC remote stores with optional TLS and bearer auth |
| Scaled mode | Implemented | v2.0.0 | `runtime`, `scale` | Multi-node Postgres + lag-aware read replicas, `LISTEN/NOTIFY` event bus, external HTTP vector index, lease-partitioned sharded workers |
| Score breakdown & explain-rank | Implemented | v0.3 / v0.8 | `inspectability`, `ranking` | Weighted score breakdowns and two-node `explain-rank` with support-chain evidence across SDK, REST, gRPC, and GraphQL |
| Write deduplication | Implemented, opt-in | v0.3 | `cost`, `non-breaking` | Content fingerprints skip repeat embedding and touch existing nodes per request or server |
| GraphQL search & inspection | Implemented | v0.3 | `inspectability`, `api` | `/graphql` search, temporal/epistemic filters, feedback, narrative, gaps, review queue, and introspection |
| Source credibility & conflict detection | Implemented | v0.1 | `epistemics` | Beta credibility model, source labels, admission gate, and write-time semantic/NLI contradiction tracking |
| Narrative retrieval & knowledge gaps | Implemented | v0.3 | `epistemics`, `active-learning` | Structured cited narrative reports, sparse knowledge-gap detection, and prioritized acquisition planning |
| Source-constrained acquisition execution | Implemented | v0.105 / v0.123 | `active-learning`, `review` | Dry-run-first connector execution, idempotency receipts, retry classification, and deferred operator review candidates |
| Feedback APIs & trust timelines | Implemented | v0.3 / v0.6 | `feedback-loop`, `audit` | Validate, refute, useful, and stale feedback across SDK, REST, gRPC, and GraphQL with durable events and trust timelines |
| Claim review queue & central worker | Implemented | v0.7 / v0.123 | `review`, `operations` | Ranked review tasks, escalation digests, append-only decisions, source trust anomaly alerts, quarantine workflow, and central review worker |
| Version & feature introspection | Implemented | v0.4 | `introspection` | REST `/v1/version`, `/v1/features`, `/v1/migrations` and GraphQL `version`, `features`, `migrations` |
| `contextdb doctor` & vector repair | Implemented | v0.4 / v0.50 | `operations`, `durability` | Live health/readiness/migration checks, `--sample-write`, `--backup-marker`, `--store-consistency`, and `contextdb repair vector-index` |
| Snapshot backup & restore | Implemented | v0.17 / v1.6.0 | `backup`, `durability` | NDJSON `snapshot export/import/verify`, incremental `--since`, presigned S3/GCS URLs, checksummed manifests, and diff preview reports |
| Native pgvector, recovery & token budgets | Implemented | v1.0.0 | `storage`, `retrieval`, `security` | Migration `006` pgvector `<=>` search, indexed write-intent recovery, `RetrieveBudgeted`, SSRF outbound defense, OpenAPI 3.1 contract |
| Background workers & OTel tracing | Implemented | v1.1.0 | `operations`, `observability` | Server-managed consolidation, SM-2 recall, RAPTOR compaction, and calibration workers; Postgres HNSW; OTLP traces; rate limits |
| Native MCP server & live event streams | Implemented | v1.2.0 / v1.10.0 | `agents`, `streaming` | `contextdb mcp` (`2025-03-26` Tools, Resources, Prompts), SSE `/events/stream`, gRPC `WatchEvents`, and LangGraph/LlamaIndex/CrewAI/PydanticAI/Vercel AI/OpenAI Agents adapters |
| Staged memory branches & Platt calibration | Implemented | v1.3.0 / v1.7.0 | `epistemics`, `multi-agent` | Isolated branch overlays with conflict guards, deduplicated quorum endorsements, SHA-256 hash-chained audit logs, and Platt calibration |
| Enterprise OIDC/JWKS, API keys & Cloud KMS | Implemented | v1.4.0 / v1.5.0 | `security`, `compliance` | Zero-dep OIDC/JWKS auth, dynamic `/v1/admin/keys`, local/Vault/AWS/GCP KMS envelope encryption + DEK rotation, Ed25519 GDPR certificates + JWKS, and TTL/PII/ABAC governance policies |
| BM25, HTTP rerankers & virtual read views | Implemented | v1.6.0 / v1.7.0 | `retrieval`, `multi-agent` | BM25 TF-IDF lexical scoring, pluggable `HTTPReranker`, and weighted cross-namespace `DB.View` / `POST /v1/views/retrieve` |
| Admin UI v3, SPDX SBOM & benchmark suite | Implemented | v1.8.0 | `ui`, `supply-chain`, `benchmarks` | Embedded Svelte 5 Admin UI (live SSE stream, API keys, graph explorer, DSL workbench), SPDX 2.3 SBOM + SLSA attestations, LongMemEval/LoCoMo/Contradiction-Stress suite |
| Sleep consolidation, entity aliases & NLI | Implemented | v1.9.0 | `epistemics`, `ingest` | Episodic-to-semantic sleep consolidation, canonical entity alias registry + GDPR entity erasure expansion, HTTP NLI classifier, document chunking with citation spans |
| Interactive `contextdb shell` REPL | Implemented | v1.10.0 | `cli` | Interactive Pipe/CQL DSL and epistemics REPL (`contextdb shell`) |
| Multi-tenant quotas, SRE pack & corpus eval | Implemented | v1.11.0 | `security`, `observability`, `benchmarks` | KV-backed `/v1/admin/tenants/{id}/quota` + `/usage`, Grafana dashboard + Helm `PrometheusRule`, and `contextdb eval corpus` JSONL runner |
| Lean core surface consolidation | Implemented | v3.0.0 | `maintenance`, `semver` | Retired dead `client.Options` fields, pre-1.0 handoff retry-fatigue webhooks, standalone crawler server, and receipt/bundle CLI scaffolding while preserving `/v1` core APIs |

Roadmap items are tracked in GitHub Milestones rather than in-repo planning documents. See the [Releases](releases/) index.
