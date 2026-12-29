package buildinfo

const (
	// Version is the current contextdb release version.
	Version = "0.123.0"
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
		Compatibility:    "non-breaking pre-1.0 minor release",
		LatestMigration:  latestMigration(migrations),
		Features:         Features(),
		Migrations:       migrations,
		RecommendedDocs:  "/contextdb/",
		ReleaseNotesPath: "/contextdb/releases/v" + Version,
	}
}

func Features() []Feature {
	return []Feature{
		{Name: "go-sdk", Status: "stable", Since: "v0.1.0", Description: "Embedded and remote Go client APIs for write, retrieve, feedback, history, and import/export."},
		{Name: "rest-api", Status: "stable", Since: "v0.1.0", Description: "HTTP API for namespace writes, retrieval, feedback, narrative reports, gaps, stats, ping, and introspection."},
		{Name: "grpc-api", Status: "stable", Since: "v0.1.0", Description: "JSON-over-gRPC API for public operations and remote store access."},
		{Name: "graphql-api", Status: "stable", Since: "v0.3.0", Description: "GraphQL search, feedback, narrative, knowledge gap, and introspection queries."},
		{Name: "embedded-badger", Status: "stable", Since: "v0.3.0", Description: "Persistent embedded graph, KV, event, and vector storage backed by Badger."},
		{Name: "postgres-standard-mode", Status: "stable", Since: "v0.1.0", Description: "Postgres-backed standard mode with schema migrations, pgvector search, and bitemporal retrieval."},
		{Name: "feedback-epistemics", Status: "stable", Since: "v0.2.0", Description: "Validate, refute, useful, and stale feedback updates node versions, utility, SM-2 metadata, and source credibility."},
		{Name: "narrative-and-gaps", Status: "stable", Since: "v0.3.0", Description: "Narrative explanations and knowledge gap detection for inspectable retrieval."},
		{Name: "feature-introspection", Status: "stable", Since: "v0.4.0", Description: "REST and GraphQL version, feature, and migration discovery endpoints."},
		{Name: "doctor-sample-write", Status: "stable", Since: "v0.4.1", Description: "Opt-in doctor write/retrieve probe for live REST deployments."},
		{Name: "doctor-store-consistency", Status: "stable", Since: "v0.49.0", Description: "Opt-in local doctor check samples graph nodes and reports vector rebuild candidates."},
		{Name: "doctor-kv-consistency", Status: "stable", Since: "v0.54.0", Description: "Opt-in doctor KV hot-key sampling reports missing cache refresh candidates."},
		{Name: "doctor-kv-derived-freshness", Status: "stable", Since: "v0.71.0", Description: "Opt-in doctor check verifies derived KV generated_at freshness with a max age."},
		{Name: "doctor-published-backup-freshness", Status: "stable", Since: "v0.57.0", Description: "Opt-in doctor check verifies published backup catalog freshness with a max age."},
		{Name: "doctor-published-backup-drift", Status: "stable", Since: "v0.62.0", Description: "Opt-in doctor check compares a local backup catalog index with published metadata."},
		{Name: "vector-index-repair", Status: "stable", Since: "v0.50.0", Description: "Dry-run-first CLI repair reindexes reviewed vector rebuild candidates from graph nodes."},
		{Name: "kv-cache-refresh-repair", Status: "stable", Since: "v0.59.0", Description: "Dry-run-first CLI repair refreshes reviewed KV hot-key cache values."},
		{Name: "kv-cache-derived-recent-nodes", Status: "stable", Since: "v0.63.0", Description: "KV cache repair can derive reviewed recent-node session context values from graph data."},
		{Name: "kv-cache-derivation-recipes", Status: "stable", Since: "v0.67.0", Description: "Docs include naming, review, and promotion recipes for derived recent-node KV values."},
		{Name: "feedback-event-log", Status: "stable", Since: "v0.5.0", Description: "Durable feedback audit events exposed through the Go SDK, REST, and GraphQL."},
		{Name: "source-trust-timeline", Status: "stable", Since: "v0.6.0", Description: "Source credibility timeline points derived from durable feedback events."},
		{Name: "claim-review-queue", Status: "stable", Since: "v0.7.0", Description: "Derived review tasks for refuted, stale, low-confidence, and contradictory claims."},
		{Name: "explain-rank", Status: "stable", Since: "v0.8.0", Description: "Compare two nodes and explain ranking differences with score component deltas."},
		{Name: "knowledge-acquisition-planner", Status: "stable", Since: "v0.9.0", Description: "Convert knowledge gaps and weak claims into prioritized source-backed acquisition tasks."},
		{Name: "doctor-backup-readiness", Status: "stable", Since: "v0.10.0", Description: "Opt-in doctor check for recent backup marker evidence."},
		{Name: "explain-rank-graph-evidence", Status: "stable", Since: "v0.11.0", Description: "Support-chain evidence and compound confidence in rank explanations."},
		{Name: "release-health-page", Status: "stable", Since: "v0.11.2", Description: "Release gate summary for unit, docs, ranking, durability, API contract, and race/soak checks."},
		{Name: "review-workflow-persistence", Status: "stable", Since: "v0.12.0", Description: "Append-only review decisions for assignment, status, resolution notes, and re-check scheduling."},
		{Name: "source-trust-anomaly-alerts", Status: "stable", Since: "v0.13.0", Description: "Review queue tasks for source credibility drops, low trust thresholds, and repeated refutations."},
		{Name: "norn-registration-helper", Status: "stable", Since: "v0.14.0", Description: "CLI helper to generate and validate contextdb Norn manifest entries."},
		{Name: "review-queue-filters", Status: "stable", Since: "v0.15.0", Description: "Review queue filters for task type, source, workflow status, and owner across Go SDK, REST, and GraphQL."},
		{Name: "norn-live-drift-check", Status: "stable", Since: "v0.16.0", Description: "CLI drift check that compares the expected contextdb Norn manifest entry with the live Norn manifest."},
		{Name: "snapshot-backup-restore", Status: "stable", Since: "v0.17.0", Description: "Public snapshot export/import helpers and CLI backup/restore commands with dry-run validation."},
		{Name: "snapshot-restore-report", Status: "stable", Since: "v0.18.0", Description: "Snapshot dry-run and import reports summarize processed lines, records, vectors, and namespace overrides."},
		{Name: "snapshot-backup-marker", Status: "stable", Since: "v0.19.0", Description: "Snapshot export can write a backup marker after a successful backup for doctor readiness checks."},
		{Name: "snapshot-diff-preview", Status: "stable", Since: "v0.20.0", Description: "Snapshot restore reports include new, changed, and unchanged node counts for previewing imports."},
		{Name: "backup-runbook", Status: "stable", Since: "v0.21.0", Description: "Documented backup workflow for scheduled snapshot export, restore preview, marker checks, and Norn pairing."},
		{Name: "backup-artifact-manifest", Status: "stable", Since: "v0.22.0", Description: "Snapshot export can write a checksummed JSON sidecar with backup metadata and record counts."},
		{Name: "backup-manifest-verify", Status: "stable", Since: "v0.23.0", Description: "Snapshot verify checks a backup file against its artifact manifest checksum, size, and record counts."},
		{Name: "restore-rehearsal", Status: "stable", Since: "v0.24.0", Description: "Snapshot rehearse verifies a backup artifact and runs a dry-run restore report in one preflight command."},
		{Name: "restore-promotion-checklist", Status: "stable", Since: "v0.25.0", Description: "Snapshot rehearsal reports include promotion metadata and a recommended import command."},
		{Name: "restore-promotion-receipt", Status: "stable", Since: "v0.26.0", Description: "Snapshot import can write a JSON promotion receipt with operator note and import counts."},
		{Name: "promotion-receipt-verify", Status: "stable", Since: "v0.27.0", Description: "Snapshot receipt verification compares promotion receipts against artifact manifests."},
		{Name: "backup-lifecycle-bundle", Status: "stable", Since: "v0.28.0", Description: "Backup runbook includes a guarded lifecycle script for export, verify, rehearse, optional promote, receipt verify, and summary output."},
		{Name: "lifecycle-summary-verify", Status: "stable", Since: "v0.29.0", Description: "Snapshot lifecycle verification checks a lifecycle summary and its referenced backup, manifest, rehearsal, promotion, and receipt-check artifacts."},
		{Name: "lifecycle-retention-report", Status: "stable", Since: "v0.30.0", Description: "Snapshot lifecycle retention reports group backup bundles and mark newest artifacts to keep versus older pruneable bundles without deleting files."},
		{Name: "lifecycle-delete-plan", Status: "stable", Since: "v0.31.0", Description: "Snapshot lifecycle retention can emit a reviewed shell deletion plan for pruneable artifacts without deleting files."},
		{Name: "lifecycle-manifest-index", Status: "stable", Since: "v0.32.0", Description: "Snapshot lifecycle index writes a compact JSON catalog of backup bundles, retention decisions, artifact sizes, and hashes."},
		{Name: "lifecycle-index-verify", Status: "stable", Since: "v0.33.0", Description: "Snapshot lifecycle index verification re-checks indexed artifact existence, sizes, and hashes."},
		{Name: "lifecycle-index-diff", Status: "stable", Since: "v0.34.0", Description: "Snapshot lifecycle index diff compares backup catalogs across runs or hosts for bundle and artifact changes."},
		{Name: "norn-manifest-publish", Status: "stable", Since: "v0.35.0", Description: "Norn manifest publish validates a dry-run plan by default and can explicitly publish the service entry to a configured Norn endpoint."},
		{Name: "lifecycle-index-publish", Status: "stable", Since: "v0.36.0", Description: "Snapshot lifecycle index publish validates and optionally sends backup catalog metadata to a configured ops endpoint without uploading backup contents."},
		{Name: "lifecycle-index-publish-drift", Status: "stable", Since: "v0.47.0", Description: "Snapshot lifecycle index publish drift compares local backup catalog metadata with the published ops payload."},
		{Name: "lifecycle-index-publish-freshness", Status: "stable", Since: "v0.52.0", Description: "Snapshot lifecycle index publish freshness checks published backup catalog generated_at against a max age."},
		{Name: "ranking-eval-snapshots", Status: "stable", Since: "v0.48.0", Description: "Ranking eval snapshots emit JSON score-drift reports for the representative corpus."},
		{Name: "ranking-eval-markdown-recap", Status: "stable", Since: "v0.55.0", Description: "CLI ranking eval can emit a compact Markdown recap for release review."},
		{Name: "ranking-eval-historical-diff", Status: "stable", Since: "v0.56.0", Description: "CLI ranking eval can compare snapshots and emit rank and score movement summaries."},
		{Name: "ranking-eval-baseline-policy", Status: "stable", Since: "v0.61.0", Description: "CLI ranking eval writes and resolves versioned baseline artifacts for release comparison."},
		{Name: "ranking-eval-baseline-retention", Status: "stable", Since: "v0.64.0", Description: "CLI ranking eval can report retained and pruneable versioned baseline artifacts."},
		{Name: "ranking-eval-baseline-delete-script", Status: "stable", Since: "v0.68.0", Description: "CLI ranking eval can emit a reviewed shell deletion plan for pruneable baseline artifacts."},
		{Name: "ranking-eval-baseline-retention-cookbook", Status: "stable", Since: "v0.72.0", Description: "Docs include keep-count and CI artifact recipes for ranking baseline retention."},
		{Name: "ranking-eval-baseline-artifact-manifest", Status: "stable", Since: "v0.76.0", Description: "CLI ranking eval retention can write a JSON artifact inventory with bytes and hashes."},
		{Name: "review-escalation-rules", Status: "stable", Since: "v0.37.0", Description: "Review queue escalation metadata flags aged assigned or snoozed items and high-priority source anomaly tasks."},
		{Name: "review-escalation-digest", Status: "stable", Since: "v0.38.0", Description: "Review escalation digests summarize escalated queue items by owner, source, item type, and escalation level."},
		{Name: "review-escalation-digest-export", Status: "stable", Since: "v0.39.0", Description: "Review escalation digest export records durable digest snapshots for review handoffs."},
		{Name: "review-handoff-feed", Status: "stable", Since: "v0.40.0", Description: "Review handoff feeds expose saved escalation digest snapshots filtered by owner and escalation level."},
		{Name: "review-handoff-webhook-plan", Status: "stable", Since: "v0.41.0", Description: "Review handoff webhook plans produce signed dry-run delivery payloads for saved escalation handoffs."},
		{Name: "review-handoff-webhook-execution", Status: "stable", Since: "v0.42.0", Description: "Review handoff webhook execution sends opt-in handoff deliveries with timeout and response capture."},
		{Name: "review-handoff-delivery-receipts", Status: "stable", Since: "v0.43.0", Description: "Review handoff delivery receipts record append-only webhook delivery audit events."},
		{Name: "review-handoff-retry-candidates", Status: "stable", Since: "v0.44.0", Description: "Review handoff retry candidates group unresolved failed webhook delivery receipts without sending retries."},
		{Name: "review-handoff-retry-execution", Status: "stable", Since: "v0.45.0", Description: "Review handoff retry execution resends unresolved failed handoff deliveries with explicit operator control."},
		{Name: "review-handoff-retry-backoff", Status: "stable", Since: "v0.46.0", Description: "Review handoff retry backoff recommendations provide read-only pacing guidance from delivery receipt history."},
		{Name: "review-handoff-retry-fatigue", Status: "stable", Since: "v0.51.0", Description: "Review handoff retry fatigue groups unresolved retry pressure by target endpoint."},
		{Name: "review-handoff-retry-fatigue-markdown", Status: "stable", Since: "v0.53.0", Description: "Review handoff retry fatigue can be exported as Markdown incident handoff notes."},
		{Name: "review-handoff-retry-fatigue-owner-groups", Status: "stable", Since: "v0.58.0", Description: "Retry fatigue summaries include owner and escalation breakdowns for workload handoffs."},
		{Name: "review-handoff-retry-fatigue-filters", Status: "stable", Since: "v0.60.0", Description: "Retry fatigue summaries can be filtered by owner and escalation level."},
		{Name: "review-handoff-retry-fatigue-cookbook", Status: "stable", Since: "v0.65.0", Description: "Docs include owner and escalation lane recipes for retry fatigue handoffs."},
		{Name: "review-handoff-retry-fatigue-presets", Status: "stable", Since: "v0.69.0", Description: "Retry fatigue supports stable preset names for repeated owner and escalation lanes."},
		{Name: "review-handoff-retry-fatigue-preset-discovery-docs", Status: "stable", Since: "v0.73.0", Description: "Docs include a compact retry fatigue preset table with expanded filters and handoff audiences."},
		{Name: "review-handoff-retry-fatigue-preset-examples", Status: "stable", Since: "v0.77.0", Description: "Retry fatigue preset metadata includes copyable REST and GraphQL filter examples."},
		{Name: "doctor-published-backup-repair-hint", Status: "stable", Since: "v0.66.0", Description: "Published backup drift reports include a dry-run publish command hint."},
		{Name: "published-backup-repair-guard", Status: "stable", Since: "v0.70.0", Description: "Docs include safety checks before executing published backup catalog replacement."},
		{Name: "published-backup-repair-receipt", Status: "stable", Since: "v0.74.0", Description: "Executed lifecycle index publish writes can record a JSON repair receipt."},
		{Name: "published-backup-repair-receipt-verify", Status: "stable", Since: "v0.78.0", Description: "Lifecycle index publish receipts can be verified against the current local index payload."},
		{Name: "doctor-kv-derived-repair-hint", Status: "stable", Since: "v0.75.0", Description: "Derived KV freshness failures include a dry-run repair kv-cache command hint."},
		{Name: "kv-derived-repair-execution-recipe", Status: "stable", Since: "v0.79.0", Description: "Docs include a guarded stale derived KV refresh checklist from doctor hint to execute."},
		{Name: "ranking-baseline-artifact-manifest-verify", Status: "stable", Since: "v0.80.0", Description: "CLI verifies ranking baseline artifact manifest paths, byte sizes, and SHA-256 hashes."},
		{Name: "review-handoff-retry-fatigue-preset-docs-test", Status: "stable", Since: "v0.81.0", Description: "Tests verify retry fatigue cookbook preset rows stay aligned with SDK metadata."},
		{Name: "doctor-published-backup-receipt-verify", Status: "stable", Since: "v0.82.0", Description: "Doctor can verify published backup repair receipts against the local lifecycle index."},
		{Name: "kv-derived-refresh-receipt", Status: "stable", Since: "v0.83.0", Description: "Executed derived KV refreshes can write receipts with value hashes and doctor confirmation commands."},
		{Name: "doctor-backup-receipt-runbook-lane", Status: "stable", Since: "v0.95.0", Description: "Published backup repair docs include a doctor receipt closure lane from freshness and drift diagnosis through verified closeout."},
		{Name: "kv-derived-refresh-receipt-verify", Status: "stable", Since: "v0.96.0", Description: "Derived KV refresh receipts can be verified against embedded reports, doctor commands, and optional reviewed value files."},
		{Name: "doctor-backup-receipt-closure-artifact-bundle", Status: "stable", Since: "v0.98.0", Description: "Published backup repair docs define stable closure artifact filenames for incident handoff bundles."},
		{Name: "kv-derived-refresh-receipt-doctor-lane", Status: "stable", Since: "v0.99.0", Description: "Doctor can verify derived KV refresh receipts and optional reviewed value files in the combined health report."},
		{Name: "ranking-baseline-manifest-verify-markdown", Status: "stable", Since: "v0.84.0", Description: "Ranking baseline manifest verification can emit Markdown release summaries."},
		{Name: "ranking-baseline-manifest-failure-annotations", Status: "stable", Since: "v0.85.0", Description: "Ranking baseline manifest verification can emit CI annotation lines for artifact failures."},
		{Name: "ranking-baseline-annotation-fixture-docs", Status: "stable", Since: "v0.86.0", Description: "Docs include a GitHub Actions recipe for ranking baseline verification JSON, Markdown, and annotation artifacts."},
		{Name: "ranking-baseline-verification-bundle", Status: "stable", Since: "v0.87.0", Description: "Ranking baseline manifest verification can write JSON, Markdown, and annotation artifacts into a stable bundle directory."},
		{Name: "ranking-baseline-bundle-index-metadata", Status: "stable", Since: "v0.88.0", Description: "Ranking baseline verification bundles include an index JSON with artifact paths, byte sizes, hashes, and status."},
		{Name: "ranking-baseline-bundle-index-verify", Status: "stable", Since: "v0.90.0", Description: "Ranking baseline verification bundle indexes can be re-verified for artifact hashes and JSON report status consistency."},
		{Name: "review-handoff-retry-fatigue-preset-schema-fixture", Status: "stable", Since: "v0.94.0", Description: "Retry fatigue preset JSON shape is guarded by a shared schema fixture across SDK and REST tests."},
		{Name: "review-handoff-retry-fatigue-preset-schema-publication", Status: "stable", Since: "v0.97.0", Description: "Retry fatigue preset JSON schema is published with the docs site for dashboard and automation consumers."},
		{Name: "published-schema-catalog", Status: "stable", Since: "v0.100.0", Description: "Docs publish a schema catalog listing stable JSON contracts for dashboards and automation consumers."},
		{Name: "published-backup-closure-bundle-manifest", Status: "stable", Since: "v0.101.0", Description: "CLI can generate a hashed closure manifest for published backup repair evidence bundles."},
		{Name: "kv-refresh-receipt-fixtures", Status: "stable", Since: "v0.102.0", Description: "Docs publish passing and failing derived KV refresh receipt fixtures for integration and CI consumers."},
		{Name: "schema-catalog-drift-annotations", Status: "stable", Since: "v0.108.0", Description: "CLI can verify the public schema catalog and emit CI annotation lines for missing or mismatched schema artifacts."},
		{Name: "published-backup-closure-bundle-verify", Status: "stable", Since: "v0.108.0", Description: "Saved published backup closure manifests can be re-verified for artifact byte counts and SHA-256 hashes."},
		{Name: "source-quarantine-workflow", Status: "stable", Since: "v0.108.0", Description: "The Go SDK can dry-run and execute source quarantine label plans for repeatedly refuted or low-trust sources."},
		{Name: "ci-release-health-artifacts", Status: "stable", Since: "v0.108.0", Description: "CI emits machine-readable release health rows from test, build, durability, Postgres, and Docker job results."},
		{Name: "durability-ci-lanes", Status: "stable", Since: "v0.108.0", Description: "CI includes race-sensitive packages, concurrent soak coverage, and Docker-backed Postgres integration smoke tests."},
		{Name: "admin-observe-dashboard", Status: "stable", Since: "v0.88.0", Description: "The observe port serves the built-in admin dashboard at /admin/."},
		{Name: "admin-belief-debugger", Status: "stable", Since: "v0.88.0", Description: "The admin dashboard includes a belief debugger API and UI for source, support, contradiction, provenance, and confidence evidence."},
		{Name: "admin-debugger-search", Status: "stable", Since: "v0.89.0", Description: "The admin debugger can search recent valid nodes by text, label, source, or ID before opening an audit."},
		{Name: "admin-metrics-dashboard", Status: "stable", Since: "v0.91.0", Description: "The admin dashboard surfaces health, ingest, retrieval, latency, and raw metrics through /admin/api/metrics."},
		{Name: "admin-svelte-shell", Status: "stable", Since: "v0.92.0", Description: "The admin dashboard is built as an embedded Svelte app while preserving the /admin/ route and debugger APIs."},
		{Name: "admin-debugger-explain-rank", Status: "stable", Since: "v0.93.0", Description: "The admin debugger can compare two nodes with explain-rank factors from the Svelte dashboard."},
		{Name: "admin-ranking-eval-dashboard", Status: "stable", Since: "v0.103.0", Description: "The admin dashboard runs the representative ranking evaluation and surfaces MRR, pass/fail, category health, query evidence, score components, and baseline deltas."},
		{Name: "admin-epistemics-visualization", Status: "stable", Since: "v0.104.0", Description: "The admin belief debugger visualizes source trust timelines, confidence history, contradiction paths, and graph/source context."},
		{Name: "acquisition-execution-connectors", Status: "stable", Since: "v0.105.0", Description: "Acquisition planner tasks can be previewed and executed through configured search or crawler connectors with source constraints."},
		{Name: "acquisition-provider-connectors", Status: "stable", Since: "v0.106.0", Description: "The connector server provides OpenAI, xAI, and Anthropic search/crawler adapters for acquisition execution."},
		{Name: "acquisition-connector-retry-receipts", Status: "stable", Since: "v0.107.0", Description: "Acquisition connector execution records append-only receipts, idempotency keys, retry classification, and retry guidance for transient failures."},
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
