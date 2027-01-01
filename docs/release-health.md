---
title: Release Health
---

# Release Health

Release health records the automated verification gates required before tagging and publishing a ContextDB release.

## Current CI & Release Gates

| Gate | Command or workflow evidence | Requirement |
|:-----|:-----------------------------|:------------|
| Static analysis | `go vet ./... && go vet -tags=integration ./...` | Required on every PR and release |
| Unit and benchmark suite | `go test -count=1 ./...` | Required on every PR and release |
| Full race and soak lane | `go test -race -count=1 ./internal/... ./pkg/... ./cmd/... ./bench/...` and `TestNamespace_ConcurrentWriteRetrieveSoak` | Required in CI `durability` job |
| Postgres 16 + pgvector integration | Docker-backed `pgvector/pgvector:pg16` running migrations `001`-`008` and `go test -race -tags integration ./internal/store/postgres ./pkg/client` | Required in CI `postgres integration` job |
| Representative ranking corpus | `TestRepresentativeCorpusRankingGolden` in `./internal/retrieval` and `contextdb eval ranking` | Required before ranking changes |
| Standardized public benchmarks | `bash scripts/run-benchmarks.sh` (`LongMemEval`, `LoCoMo`, `Contradiction-Stress`) and `contextdb eval corpus` | Verified in CI |
| Embedded Admin UI & VitePress docs | `npm run admin:build && npm test && npm run docs:build` | Required in CI `test` and `build` jobs |
| Python & TypeScript SDKs | `pytest -v tests/` (`sdk/python`) and `npm test` (`sdk/typescript`) | Required in CI `sdks` job |
| Helm chart & multi-arch Docker | `helm lint deploy/helm/contextdb`, `helm template`, and `docker buildx` (`linux/amd64`, `linux/arm64`) | Required in CI `helm` and `docker` jobs |
| Supply-chain artifacts | SPDX 2.3 SBOM (`scripts/generate-spdx-sbom.sh`) and GitHub SLSA build provenance attestations | Generated on every tagged release |

The `.github/workflows/ci.yml` `release-health` job emits machine-readable `release-health.json` and `release-health-row.md` artifacts directly from the `test`, `sdks`, `helm`, `build`, `durability`, `postgres integration`, and `docker` job outcomes.

## Stable Release History

| Release | CI Gates (10/10) | Postgres 16 Migrations | SDKs & Docs | Supply Chain | Highlights |
|:--------|:-----------------|:-----------------------|:------------|:-------------|:-----------|
| `v3.0.2` | Passed | `001`-`008` verified | Go, Python, TS, VitePress passed | SPDX 2.3 + SLSA | `contextdb eval corpus` CLI flag aliases (`--dataset`, `--top-k`, `--out`), `sample_corpus.jsonl`, and `README.md` public import polish |
| `v3.0.1` | Passed | `001`-`008` verified | Go, Python, TS, VitePress passed | SPDX 2.3 + SLSA | Documentation, examples, SDK/MCP/Helm reference refresh, and `context-kitchen-sink v3.0.0` alignment |
| `v3.0.0` | Passed | `001`-`008` verified | Go, Python, TS, VitePress passed | SPDX 2.3 + SLSA | Lean core surface cull; retired dead options, 111 `v0.x` micro-release pages, and pre-1.0 handoff/receipt/connector scaffolding |
| `v2.0.0` | Passed | `001`-`008` verified | Go, Python, TS, VitePress passed | SPDX 2.3 + SLSA | Multi-node Scaled Mode, Postgres `LISTEN/NOTIFY` event bus, declarative partitioning, lag-aware read replicas, HTTP vector adapter |
| `v1.11.0` | Passed | `001`-`007` verified | Go, Python, TS, VitePress passed | SPDX 2.3 + SLSA | Per-tenant resource quotas, Grafana + Helm `PrometheusRule`, `contextdb eval corpus` |
| `v1.10.0` | Passed | `001`-`007` verified | Go, Python, TS, VitePress passed | SPDX 2.3 + SLSA | MCP `2025-03-26`, `contextdb shell` REPL, CrewAI and PydanticAI adapters |
| `v1.9.0` | Passed | `001`-`007` verified | Go, Python, TS, VitePress passed | SPDX 2.3 + SLSA | Sleep consolidation, canonical entity aliases + GDPR expansion, HTTP NLI classifier, document chunking |
| `v1.8.0` | Passed | `001`-`007` verified | Go, Python, TS, VitePress passed | SPDX 2.3 + SLSA | Svelte 5 Admin UI v3, SPDX 2.3 SBOM + SLSA attestations, LongMemEval/LoCoMo/Contradiction-Stress suite |
| `v1.0.0` - `v1.7.0` | Passed | `001`-`007` verified | Go, Python, TS, VitePress passed | Checksums + GHCR | Core GA, background workers, MCP/SSE streams, quorum branches, OIDC/JWKS + Cloud KMS, BM25 + HTTP reranker, virtual views |
