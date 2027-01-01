package buildinfo

const (
	// Version is the current contextdb release version.
	Version = "3.0.1"
)

type Feature struct {
	Name        string `json:"name"`
	Status      string `json:"status"`
	Since       string `json:"since"`
	Description string `json:"description"`
}

type Migration struct {
	Version int    `json:"version"`
	Name    string `json:"name"`
}

type Info struct {
	Version          string      `json:"version"`
	APIVersion       string      `json:"api_version"`
	DocsVersion      string      `json:"docs_version"`
	Compatibility    string      `json:"compatibility"`
	LatestMigration  int         `json:"latest_migration"`
	Features         []Feature   `json:"features"`
	Migrations       []Migration `json:"migrations"`
	RecommendedDocs  string      `json:"recommended_docs"`
	ReleaseNotesPath string      `json:"release_notes_path"`
}

func Current(migrations []Migration) Info {
	return Info{
		Version:          Version,
		APIVersion:       "v1",
		DocsVersion:      Version,
		Compatibility:    "v3.0.1 lean core (/v1 API compatible; pre-1.0 handoff/receipt/connector scaffolding retired)",
		LatestMigration:  latestMigration(migrations),
		Features:         Features(),
		Migrations:       migrations,
		RecommendedDocs:  "/contextdb/",
		ReleaseNotesPath: "/contextdb/releases/v" + Version,
	}
}

func Features() []Feature {
	return []Feature{
		{Name: "go-sdk", Status: "stable", Since: "v0.1.0", Description: "Embedded, standard Postgres, scaled, and remote Go client APIs."},
		{Name: "rest-api", Status: "stable", Since: "v0.1.0", Description: "HTTP /v1 API for writes, retrieval, feedback, epistemics, branches, views, compliance, and admin controls."},
		{Name: "grpc-api", Status: "stable", Since: "v0.1.0", Description: "JSON-over-gRPC API for public operations, WatchEvents streams, and remote store access."},
		{Name: "graphql-api", Status: "stable", Since: "v0.3.0", Description: "GraphQL search, feedback, narrative, knowledge gap, explain-rank, review queue, and introspection queries."},
		{Name: "embedded-badger", Status: "stable", Since: "v0.3.0", Description: "Persistent embedded graph, KV, event, lexical, and HNSW (optional int8) vector storage backed by BadgerDB."},
		{Name: "postgres-standard-mode", Status: "stable", Since: "v0.1.0", Description: "Postgres-backed standard mode with schema migrations, pgvector search, and bitemporal retrieval."},
		{Name: "scaled-mode", Status: "stable", Since: "v2.0.0", Description: "Multi-node Scaled Mode with Postgres LISTEN/NOTIFY event fan-out, declarative partitioning, lag-aware read replicas, external HTTP vector index, and lease-partitioned workers."},
		{Name: "feedback-epistemics", Status: "stable", Since: "v0.2.0", Description: "Validate, refute, useful, and stale feedback updates node versions, utility, SM-2 metadata, and Beta source credibility."},
		{Name: "narrative-and-gaps", Status: "stable", Since: "v0.3.0", Description: "Narrative explanations, knowledge gap detection, and source-constrained acquisition planning."},
		{Name: "explain-rank", Status: "stable", Since: "v0.8.0", Description: "Compare two nodes with score component deltas, support-chain evidence, and compound confidence."},
		{Name: "claim-review-queue", Status: "stable", Since: "v0.7.0", Description: "Derived review queue, escalation digests, durable review decisions, source anomaly alerts, and central review worker."},
		{Name: "source-quarantine-workflow", Status: "stable", Since: "v0.108.0", Description: "Dry-run and execute source quarantine label plans for repeatedly refuted or low-trust sources."},
		{Name: "feature-introspection", Status: "stable", Since: "v0.4.0", Description: "REST and GraphQL version, feature, and migration discovery endpoints."},
		{Name: "doctor-health-checks", Status: "stable", Since: "v0.4.0", Description: "Live REST/observe health, migration, sample-write, backup-marker, and local store-consistency checks."},
		{Name: "vector-index-repair", Status: "stable", Since: "v0.50.0", Description: "Dry-run-first CLI repair reindexes reviewed vector rebuild candidates from graph nodes."},
		{Name: "snapshot-backup-restore", Status: "stable", Since: "v0.17.0", Description: "NDJSON snapshot export, incremental --since, presigned S3/GCS upload/download, checksummed manifests, and dry-run import reports."},
		{Name: "token-budgeted-retrieval", Status: "stable", Since: "v1.0.0", Description: "Token-budgeted retrieval envelopes, Pipe/CQL query DSL, belief diffs, and recoverable write intents."},
		{Name: "background-workers-and-otel", Status: "stable", Since: "v1.1.0", Description: "Managed consolidation, SM-2 recall, expiry, and calibration workers with OTLP tracing and per-tenant rate limits."},
		{Name: "mcp-and-event-streams", Status: "stable", Since: "v1.2.0", Description: "Native MCP 2025-03-26 server (Tools, Resources, Prompts), SSE /events/stream, gRPC WatchEvents, and Python/TS agent adapters."},
		{Name: "staged-branches-and-calibration", Status: "stable", Since: "v1.3.0", Description: "Staged memory branches with quorum endorsements, SHA-256 hash-chained audit logs, provenance citations, and Platt calibration."},
		{Name: "enterprise-auth-and-kms", Status: "stable", Since: "v1.4.0", Description: "Zero-dep OIDC/JWKS auth, dynamic API keys, local/Vault/AWS/GCP KMS envelope encryption with DEK rotation, and Ed25519 GDPR certificates."},
		{Name: "governance-policies", Status: "stable", Since: "v1.5.0", Description: "Declarative namespace TTL, PII scrub/reject, and ABAC governance policies plus /v1/gdpr/public-keys JWKS."},
		{Name: "bm25-and-http-reranker", Status: "stable", Since: "v1.6.0", Description: "BM25 lexical scoring, pluggable HTTP cross-encoder reranker, and Postgres read-replica routing."},
		{Name: "virtual-read-views", Status: "stable", Since: "v1.7.0", Description: "Weighted cross-namespace virtual read views across Go, REST, MCP, Python, and TypeScript SDKs."},
		{Name: "admin-ui-v3-and-sbom", Status: "stable", Since: "v1.8.0", Description: "Embedded Svelte 5 Admin UI with live SSE stream, belief debugger, graph explorer, DSL workbench, SPDX 2.3 SBOM, and SLSA attestations."},
		{Name: "sleep-consolidation-and-nli", Status: "stable", Since: "v1.9.0", Description: "Episodic-to-semantic sleep consolidation, canonical entity alias resolution, HTTP NLI contradiction classifier, and document chunking."},
		{Name: "interactive-shell-repl", Status: "stable", Since: "v1.10.0", Description: "Interactive contextdb shell DSL/epistemics REPL plus CrewAI and PydanticAI memory adapters."},
		{Name: "tenant-quotas-and-corpus-eval", Status: "stable", Since: "v1.11.0", Description: "KV-backed per-tenant storage/QPS quotas, Grafana + PrometheusRule SRE pack, and external JSONL corpus evaluator."},
	}
}

func latestMigration(migrations []Migration) int {
	latest := 0
	for _, migration := range migrations {
		if migration.Version > latest {
			latest = migration.Version
		}
	}
	return latest
}
