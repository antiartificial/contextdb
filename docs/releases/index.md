---
title: Releases
---

# Releases

[v3.0.2 release](v3.0.2)

Release notes summarize what changed, why it matters, and which docs to read next. The main docs track the latest stable release; feature tables record the version where major capabilities were introduced.

| Release | Date | Theme |
|:--------|:-----|:------|
| [v3.0.2](v3.0.2) | 2027-01-01 | Corpus eval CLI flag ergonomics (`--dataset`, `--top-k`, `--out`), bundled `testdata/sample_corpus.jsonl`, and `README.md` public SDK snippet polish |
| [v3.0.1](v3.0.1) | 2027-01-01 | Documentation, examples, and playground alignment: removed retired pre-1.0 CLI/webhook references across all guides and added runnable `v3` recipes for Scaled Mode, quorum branches, virtual views, sleep consolidation, entity aliases, MCP `2025-03-26`, and `contextdb shell` |
| [v3.0.0](v3.0.0) | 2027-01-01 | Lean core and pre-1.0 surface cull: removed dead `client.Options` fields, unused font assets, 111 `v0.x` micro-release pages, pre-1.0 handoff/receipt/connector scaffolding, and redundant synthetic benchmark runners |
| [v2.0.0](v2.0.0) | 2026-12-31 | Multi-node horizontal scale (Scaled Mode): Postgres `LISTEN/NOTIFY` distributed event bus, migration `008` declarative partitioning + lag-aware read-replica routing, external HTTP vector adapter, lease-partitioned sharded workers |
| [v1.11.0](v1.11.0) | 2026-12-31 | Multi-tenant quotas, SRE observability pack, and real-corpus benchmarks: per-tenant storage/QPS quotas + metering, Grafana dashboard + Helm `PrometheusRule`, `contextdb eval corpus` JSONL runner |
| [v1.10.0](v1.10.0) | 2026-12-31 | MCP v2, interactive CLI shell, and modularity: MCP `2025-03-26` Resources/Prompts/branch/view tools, `contextdb shell` REPL, CrewAI and PydanticAI adapters, admin/mcp decomposition |
| [v1.9.0](v1.9.0) | 2026-12-31 | Cognitive memory consolidation, entity resolution, and NLI conflicts: episodic-to-semantic sleep consolidation, canonical entity alias registry + GDPR entity erasure expansion, HTTP NLI classifier, document chunking with citation spans |
| [v1.8.0](v1.8.0) | 2026-12-31 | Live Admin UI v3, supply-chain signing, and public benchmark CI: Svelte 5 runes migration + live SSE stream + API Keys tab, SPDX 2.3 SBOM + SLSA provenance + Cosign hooks, LongMemEval/LoCoMo/Contradiction-Stress suite |
| [v1.7.0](v1.7.0) | 2026-12-31 | Multi-agent merge workflows, virtual views, and ecosystem sync: quorum branch endorsements + review queue integration, weighted cross-namespace virtual read views, Python/TS SDK enterprise parity + OIDC token providers |
| [v1.6.0](v1.6.0) | 2026-12-31 | Retrieval quality, edge compression, and Postgres scale: BM25 + HTTP reranker, Postgres read-replica routing + migration `007`, incremental/object-store snapshots, BadgerDB int8 quantization |
| [v1.5.0](v1.5.0) | 2026-12-31 | Production compliance and policy engine: persistent GDPR signing keys + JWKS, AWS/GCP KMS + online DEK rotation, declarative namespace governance policies |
| [v1.4.0](v1.4.0) | 2026-12-30 | Enterprise auth, governance, and Admin UI v2: OIDC/JWKS + dynamic API keys, KMS envelope encryption, signed GDPR certificates, graph/DSL/quarantine admin views, modular server/CLI decomposition |
| [v1.3.0](v1.3.0) | 2026-12-29 | Multi-agent epistemics: staged memory branches, tamper-evident provenance chains, calibration worker |
| [v1.2.0](v1.2.0) | 2026-12-29 | Agent ecosystem: native MCP server, LangGraph/LlamaIndex/Vercel AI/OpenAI Agents adapters, SSE + gRPC belief streams |
| [v1.1.0](v1.1.0) | 2026-12-29 | Operational maturity and retrieval scale: server workers, Badger lexical index, Postgres HNSW, OTel tracing, rate limits, Homebrew |
| [v1.0.0](v1.0.0) | 2026-12-28 | Stable release: security, storage integrity, epistemics, pgvector, SDK parity, and hardened packaging |
| [Pre-1.0 Archive](pre-1.0-archive) | 2026 | Consolidated summary of `v0.1.0` through `v0.123.0` pre-release milestones |
