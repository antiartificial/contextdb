//go:build integration

package postgres

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestUpgradeExistingSchemaAddsLexicalIndex(t *testing.T) {
	dsn := os.Getenv("CONTEXTDB_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CONTEXTDB_TEST_POSTGRES_DSN is required")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "contextdb_upgrade_" + uuid.NewString()[:8]
	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), `DROP SCHEMA `+schema+` CASCADE`)
		admin.Close()
	})
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for version, name := range []string{"001_initial.sql", "002_node_fingerprints.sql", "003_edge_versions.sql"} {
		body, err := migrations.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(body)); err != nil {
			t.Fatalf("apply %s: %v", name, err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ($1)`, version+1); err != nil {
			t.Fatal(err)
		}
	}
	g := NewGraphStore(pool)
	now := time.Now().Add(-time.Minute)
	node := core.Node{ID: uuid.New(), Namespace: schema, Properties: map[string]any{"text": "Historical INV-77 evidence"}, ValidFrom: now, TxTime: now}
	if err := g.UpsertNode(ctx, node); err != nil {
		t.Fatal(err)
	}
	m := NewMigrator(pool)
	if err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	version, err := m.Version(ctx)
	if err != nil || version < 5 {
		t.Fatalf("migration version = %d, %v", version, err)
	}
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname = $1 AND indexname = 'idx_nodes_lexical_trgm')`, schema).Scan(&exists); err != nil || !exists {
		t.Fatalf("lexical index missing: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO nodes(id, namespace, properties, valid_from, tx_time)
		SELECT gen_random_uuid(), $1, jsonb_build_object('text', 'unrelated record ' || i), $2, $2
		FROM generate_series(1, 5000) AS i`, schema, now); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `ANALYZE nodes`); err != nil {
		t.Fatal(err)
	}
	planTx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer planTx.Rollback(ctx)
	if _, err := planTx.Exec(ctx, `SET LOCAL enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	rows, err := planTx.Query(ctx, `EXPLAIN SELECT id FROM nodes WHERE lower(CASE
		WHEN jsonb_typeof(properties->'text') = 'string' THEN properties->>'text'
		WHEN jsonb_typeof(properties->'content') = 'string' THEN properties->>'content'
		ELSE '' END) LIKE ANY($1)`, []string{"%inv-77%"})
	if err != nil {
		t.Fatal(err)
	}
	var plan strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(line)
		plan.WriteByte('\n')
	}
	rows.Close()
	if err := planTx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.String(), "idx_nodes_lexical_trgm") {
		var def string
		_ = pool.QueryRow(ctx, `SELECT indexdef FROM pg_indexes WHERE schemaname = $1 AND indexname = 'idx_nodes_lexical_trgm'`, schema).Scan(&def)
		t.Fatalf("query plan does not use lexical index:\n%s\nindex: %s", plan.String(), def)
	}
	got, err := g.SearchText(ctx, store.TextQuery{Namespace: schema, Text: "what is invoice INV-77", ValidAt: time.Now(), KnownAt: time.Now()})
	if err != nil || len(got) != 1 || got[0].Node.ID != node.ID {
		t.Fatalf("pre-upgrade node retrieval: %+v, %v", got, err)
	}
}

func TestMigratorConcurrentUpSerializesCleanly(t *testing.T) {
	dsn := os.Getenv("CONTEXTDB_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CONTEXTDB_TEST_POSTGRES_DSN is required")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "contextdb_conc_" + uuid.NewString()[:8]
	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), `DROP SCHEMA `+schema+` CASCADE`)
		admin.Close()
	})
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		go func() {
			errs <- NewMigrator(pool).Up(ctx)
		}()
	}
	for i := 0; i < 4; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent migrator.Up failed: %v", err)
		}
	}
}

func TestPostgresVectorSearchUsesPGVectorAndIntentIndexes(t *testing.T) {
	dsn := os.Getenv("CONTEXTDB_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CONTEXTDB_TEST_POSTGRES_DSN is required")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "contextdb_pgvec_" + uuid.NewString()[:8]
	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), `DROP SCHEMA `+schema+` CASCADE`)
		admin.Close()
	})
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	m := NewMigrator(pool)
	if err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	v, err := m.Version(ctx)
	if err != nil || v < 6 {
		t.Fatalf("expected migration version >= 6, got %d (%v)", v, err)
	}

	// Verify 006 indexes exist.
	for _, idx := range []string{"idx_events_ns_type_op", "idx_events_ns_type_id", "idx_vector_entries_ns_node"} {
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname = $1 AND indexname = $2)`, schema, idx).Scan(&exists); err != nil || !exists {
			t.Fatalf("expected index %s to exist: %v", idx, err)
		}
	}

	// Verify pgvector embedding column is populated and queried via <=>.
	g := NewGraphStore(pool)
	vecs := NewVectorIndex(pool)
	evLog := NewEventLog(pool)
	now := time.Now().Add(-time.Minute)

	n1 := core.Node{ID: uuid.New(), Namespace: schema, Labels: []string{"Alpha"}, Properties: map[string]any{"text": "first vector"}, ValidFrom: now, TxTime: now}
	n2 := core.Node{ID: uuid.New(), Namespace: schema, Labels: []string{"Beta"}, Properties: map[string]any{"text": "second vector"}, ValidFrom: now, TxTime: now}
	if err := g.UpsertNode(ctx, n1); err != nil {
		t.Fatal(err)
	}
	if err := g.UpsertNode(ctx, n2); err != nil {
		t.Fatal(err)
	}
	if err := vecs.Index(ctx, core.VectorEntry{ID: uuid.New(), Namespace: schema, NodeID: &n1.ID, Vector: []float32{1, 0, 0, 0}, Text: "first vector"}); err != nil {
		t.Fatal(err)
	}
	if err := vecs.Index(ctx, core.VectorEntry{ID: uuid.New(), Namespace: schema, NodeID: &n2.ID, Vector: []float32{0, 1, 0, 0}, Text: "second vector"}); err != nil {
		t.Fatal(err)
	}

	var populated int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM vector_entries WHERE namespace = $1 AND embedding IS NOT NULL`, schema).Scan(&populated); err != nil || populated != 2 {
		t.Fatalf("expected 2 non-null pgvector embeddings, got %d (%v)", populated, err)
	}

	hits, err := vecs.Search(ctx, store.VectorQuery{Namespace: schema, Vector: []float32{0.99, 0.05, 0, 0}, TopK: 1, Labels: []string{"Alpha"}})
	if err != nil || len(hits) != 1 || hits[0].Node.ID != n1.ID {
		t.Fatalf("pgvector search returned %+v err=%v", hits, err)
	}

	// Verify indexed EventLookup methods.
	opID := uuid.New()
	if err := evLog.Append(ctx, store.Event{ID: opID, Namespace: schema, Type: store.EventWriteIntent, Payload: []byte(`{"id":"` + opID.String() + `"}`), TxTime: now}); err != nil {
		t.Fatal(err)
	}
	if err := evLog.Append(ctx, store.Event{ID: uuid.New(), Namespace: schema, Type: store.EventWriteComplete, Payload: []byte(`{"operation_id":"` + opID.String() + `"}`), TxTime: now.Add(time.Second)}); err != nil {
		t.Fatal(err)
	}
	has, err := evLog.HasEvent(ctx, schema, opID)
	if err != nil || !has {
		t.Fatalf("expected HasEvent=true, got %v err=%v", has, err)
	}
	intentEvs, err := evLog.WriteIntentEvents(ctx, schema, opID)
	if err != nil || len(intentEvs) != 2 {
		t.Fatalf("expected 2 WriteIntentEvents, got %d err=%v", len(intentEvs), err)
	}

	// Verify migration 008 partitioned tables and replica lag probe function.
	if v < 8 {
		t.Fatalf("expected migration version >= 8, got %d", v)
	}
	var partName string
	if err := pool.QueryRow(ctx, `SELECT contextdb_ensure_events_partition(now())`).Scan(&partName); err != nil || !strings.HasPrefix(partName, "events_partitioned_") {
		t.Fatalf("contextdb_ensure_events_partition failed: %q err=%v", partName, err)
	}
	probe := NewReplicaLagProbe(pool)
	if lag, err := probe(ctx); err != nil || lag != 0 {
		t.Fatalf("expected primary replica lag=0, got %v err=%v", lag, err)
	}
}
