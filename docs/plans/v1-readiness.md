---
title: v1 readiness gates
---

# v1 readiness gates

This record tracks the verification gates required for `v1.0.0`. All six readiness milestones (`M0` through `M6`) are implemented and verified locally; tagging `v1.0.0` waits for PR review and merge to `main`.

## Supported v1.0.0 contract

| Area | Frozen v1.0.0 contract |
|:--|:--|
| Storage | Embedded BadgerDB (with periodic value-log GC and HNSW) and PostgreSQL 16+ with `pgvector` and `pg_trgm`. In-memory mode remains available for tests and local development. |
| APIs | Go SDK (`pkg/client`, `pkg/advanced`), REST `/v1` (`api/openapi.yaml`), GraphQL `/graphql` (`api/graphql/schema.graphql`), JSON-over-gRPC (`api/proto/contextdb/v1/service.proto`), Python sync/async SDK (`sdk/python`), TypeScript ESM SDK (`sdk/typescript`). |
| Security | Exact configured bearer tokens (`CONTEXTDB_AUTH_TOKENS`) with `read`/`write`/`admin` roles and tenant isolation across REST, GraphQL, gRPC unary/stream, and Admin APIs; dial-time SSRF protection on webhooks and acquisition connectors; request body limits, HTTP timeouts, and optional TLS. |
| Query time | `ValidAt` is effective time and `KnownAt` is knowledge time. Historical answers select the version known at `KnownAt` and test validity at `ValidAt`. |
| Provenance | Content deduplication is opt-in. Independent source assertions can be inspected and retracted individually; final assertion retraction commits node and audit edge atomically. |
| Operations | Non-blocking `CREATE INDEX CONCURRENTLY` migrations serialized via advisory lock, lossless all-version NDJSON snapshot export/import with manifest verification, authenticated `contextdb doctor` with `/readyz`, hardened non-root Docker image (`65532:65532`), and Helm chart with Kubernetes Secrets. |

## Gate status

| Gate | Status | Evidence |
|:--|:--|:--|
| Security and multi-tenancy | **Closed** | `internal/outbound` SSRF tests, `internal/server/security_m1_test.go` (RBAC, GraphQL, gRPC, Admin tenant isolation, authenticated `ModeRemote`), live server verification (`unauth /admin/api/metrics = 401`, `/admin/ = 200`, `auth /admin/api/metrics = 200`). |
| Storage integrity and snapshots | **Closed** | `pkg/client/m2_integrity_test.go`, `internal/store/storetest`, lossless all-version snapshot export/verify/rehearse on live Postgres (`backup.ndjson` + `backup.manifest.json`), Badger periodic ValueLogGC and HNSW edge guards. |
| Epistemics and retrieval quality | **Closed** | `pkg/client/m3_epistemics_test.go`, representative ranking eval 13/13 (MRR@5 `0.897`), MTEB suite (`NDCG@10=0.716`, `R@5=80.6%`, `R@10=95.8%`, `MRR=0.639`), and `TestV1SourcedEvalSuite` passing on both Badger and Postgres (identifiers, corrected claims, conflicting sources, late-arriving evidence, abstention, and `RetrieveBudgeted` token packing). |
| Postgres pgvector and indexing | **Closed** | Migration `006_pgvector_and_intent_indexes.sql` (`vector_entries.embedding`, `idx_events_ns_type_op`, `idx_events_ns_type_id`, `idx_vector_entries_ns_node`), SQL `<=>` cosine search, `store.EventLookup`, and 11 live Docker Postgres `-tags integration` tests passing under `-race`. |
| Public contract and SDK parity | **Closed** | `api/openapi.yaml`, aligned `service.proto`, Python SDK (`pytest` 7/7), TypeScript ESM SDK (`tsc` + `node --test` 8/8 importing `dist/index.js`), Admin UI (`npm run admin:build` + `npm test` 4/4), and VitePress `npm run docs:build`. |
| Packaging, CI, and release rehearsal | **Closed** | Hardened non-root Dockerfile, Helm chart validated with `alpine/helm:3.17.3` (`helm lint` 0 failures + embedded multi-replica guard verified), version metadata test covering Go/Node/TS/Python/Helm, live authenticated Postgres server + `contextdb doctor --token --observe-url --sample-write` passing all 6 checks. |
