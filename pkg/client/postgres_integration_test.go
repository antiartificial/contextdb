//go:build integration
// +build integration

package client_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antiartificial/contextdb/internal/compact"
	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/internal/observe"
	"github.com/antiartificial/contextdb/internal/store"
	"github.com/antiartificial/contextdb/pkg/client"
)

func TestPostgresHistoricalLexicalAndSourceLifecycle(t *testing.T) {
	dsn := os.Getenv("CONTEXTDB_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CONTEXTDB_TEST_POSTGRES_DSN is required")
	}
	ctx := context.Background()
	db := client.MustOpen(client.Options{Mode: client.ModeStandard, DSN: dsn})
	defer db.Close()
	nsID := "test:postgres-lifecycle:" + uuid.NewString()
	ns := db.Namespace(nsID, namespace.ModeGeneral)
	first, err := ns.Write(ctx, client.WriteRequest{Content: "Invoice INV-8Q7A was approved", SourceID: "ledger", Dedup: true, Confidence: .9})
	if err != nil {
		t.Fatal(err)
	}
	_, err = ns.Write(ctx, client.WriteRequest{Content: "Invoice INV-8Q7A was approved", SourceID: "audit", Dedup: true, Confidence: .8})
	if err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	at := before.Add(time.Second)
	if err := ns.RetractSourceAssertion(ctx, first.NodeID, "ledger", "corrected", at); err != nil {
		t.Fatal(err)
	}
	query := client.RetrieveRequest{Text: "INV-8Q7A", ValidAt: at.Add(time.Second), KnownAt: before, IncludeSourceIDs: []string{"ledger"}}
	old, err := ns.Retrieve(ctx, query)
	if err != nil || len(old) != 1 {
		t.Fatalf("old source: %v %+v", err, old)
	}
	query.KnownAt = at.Add(time.Second)
	removed, err := ns.Retrieve(ctx, query)
	if err != nil || len(removed) != 0 {
		t.Fatalf("removed source: %v %+v", err, removed)
	}
	query.IncludeSourceIDs = []string{"audit"}
	surviving, err := ns.Retrieve(ctx, query)
	if err != nil || len(surviving) != 1 {
		t.Fatalf("surviving source: %v %+v", err, surviving)
	}
	graph, _, _, _ := db.Stores()
	src, dst, edgeID := uuid.New(), uuid.New(), uuid.New()
	base := time.Now().Add(-time.Hour)
	for _, id := range []uuid.UUID{src, dst} {
		if err := graph.UpsertNode(ctx, core.Node{ID: id, Namespace: nsID, Labels: []string{"Claim"}, Properties: map[string]any{"text": id.String()}, ValidFrom: base, TxTime: base}); err != nil {
			t.Fatal(err)
		}
	}
	if err := graph.UpsertEdge(ctx, core.Edge{ID: edgeID, Namespace: nsID, Src: src, Dst: dst, Type: "supports", Weight: 1, ValidFrom: base, TxTime: base}); err != nil {
		t.Fatal(err)
	}
	invalidateAt := time.Now().Add(time.Second)
	if err := graph.InvalidateEdge(ctx, nsID, edgeID, invalidateAt); err != nil {
		t.Fatal(err)
	}
	walk := store.WalkQuery{Namespace: nsID, SeedIDs: []uuid.UUID{src}, MaxDepth: 3, AsOf: invalidateAt.Add(time.Second), KnownAt: invalidateAt.Add(-time.Second)}
	prior, err := graph.Walk(ctx, walk)
	if err != nil || len(prior) != 2 {
		t.Fatalf("historical edge: %v %+v", err, prior)
	}
	walk.KnownAt = invalidateAt.Add(time.Second)
	later, err := graph.Walk(ctx, walk)
	if err != nil || len(later) != 1 {
		t.Fatalf("invalidated edge: %v %+v", err, later)
	}
}

func TestPostgresLexicalCandidatesKeepHistoricalAndLiteralMatches(t *testing.T) {
	dsn := os.Getenv("CONTEXTDB_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CONTEXTDB_TEST_POSTGRES_DSN is required")
	}
	ctx := context.Background()
	db := client.MustOpen(client.Options{Mode: client.ModeStandard, DSN: dsn})
	defer db.Close()
	g, _, _, _ := db.Stores()
	ns := "test:lexical-index:" + uuid.NewString()
	lexical := g.(store.LexicalIndex)
	base := time.Now().Add(-time.Hour).Truncate(time.Second)
	id := uuid.New()
	n := core.Node{ID: id, Namespace: ns, Properties: map[string]any{"text": "Invoice INV-8Q7A is 50% complete"}, ValidFrom: base, TxTime: base}
	if err := g.UpsertNode(ctx, n); err != nil {
		t.Fatal(err)
	}
	n.Properties = map[string]any{"text": "Replaced invoice"}
	n.TxTime = base.Add(time.Minute)
	if err := g.UpsertNode(ctx, n); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		query string
		known time.Time
		want  int
	}{
		{"INV-8Q7A", base.Add(time.Second), 1},
		{"50%", base.Add(time.Second), 1},
		{"INV-8Q7A", base.Add(2 * time.Minute), 0},
	} {
		got, err := lexical.SearchText(ctx, store.TextQuery{Namespace: ns, Text: tc.query, ValidAt: base.Add(2 * time.Minute), KnownAt: tc.known})
		if err != nil || len(got) != tc.want {
			t.Fatalf("query %q known %s: got %d, want %d: %v", tc.query, tc.known, len(got), tc.want, err)
		}
	}
	content := core.Node{ID: uuid.New(), Namespace: ns, Properties: map[string]any{"text": 42, "content": "Fallback%_literal"}, ValidFrom: base, TxTime: base}
	if err := g.UpsertNode(ctx, content); err != nil {
		t.Fatal(err)
	}
	got, err := lexical.SearchText(ctx, store.TextQuery{Namespace: ns, Text: "Fallback%_literal", ValidAt: base.Add(time.Minute), KnownAt: base.Add(time.Minute)})
	if err != nil || len(got) != 1 || got[0].Node.ID != content.ID {
		t.Fatalf("content fallback: %+v, %v", got, err)
	}
}

func TestPostgresRepeatedEdgeEditsPreserveHistoricalWalks(t *testing.T) {
	dsn := os.Getenv("CONTEXTDB_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CONTEXTDB_TEST_POSTGRES_DSN is required")
	}
	ctx := context.Background()
	db := client.MustOpen(client.Options{Mode: client.ModeStandard, DSN: dsn})
	defer db.Close()
	g, _, _, _ := db.Stores()
	ns := "test:edge-history:" + uuid.NewString()
	base := time.Now().Add(-10 * time.Hour).Truncate(time.Second)
	a, b, c, edgeID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{a, b, c} {
		if err := g.UpsertNode(ctx, core.Node{ID: id, Namespace: ns, Labels: []string{"Claim"}, Properties: map[string]any{"text": id.String()}, ValidFrom: base, TxTime: base}); err != nil {
			t.Fatal(err)
		}
	}
	e := core.Edge{ID: edgeID, Namespace: ns, Src: a, Dst: c, Type: "supports", Weight: 1, ValidFrom: base, TxTime: base}
	if err := g.UpsertEdge(ctx, e); err != nil {
		t.Fatal(err)
	}
	e.Weight, e.TxTime = .2, base.Add(2*time.Hour)
	if err := g.UpsertEdge(ctx, e); err != nil {
		t.Fatal(err)
	}
	e.Src, e.Weight, e.TxTime = b, 1, base.Add(4*time.Hour)
	if err := g.UpsertEdge(ctx, e); err != nil {
		t.Fatal(err)
	}
	if err := g.InvalidateEdge(ctx, ns, edgeID, base.Add(6*time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		seed  uuid.UUID
		known int
		want  int
	}{
		{a, 1, 2}, {a, 3, 1}, {a, 5, 1}, {b, 5, 2}, {b, 7, 1},
	} {
		got, err := g.Walk(ctx, store.WalkQuery{Namespace: ns, SeedIDs: []uuid.UUID{tc.seed}, MaxDepth: 3, AsOf: base.Add(7 * time.Hour), KnownAt: base.Add(time.Duration(tc.known) * time.Hour), MinWeight: .5})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != tc.want {
			t.Fatalf("seed %s known +%dh: got %d, want %d", tc.seed, tc.known, len(got), tc.want)
		}
	}
}

func TestPostgresConcurrentSourceRetractionsAcrossConnections(t *testing.T) {
	dsn := os.Getenv("CONTEXTDB_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CONTEXTDB_TEST_POSTGRES_DSN is required")
	}
	ctx := context.Background()
	first := client.MustOpen(client.Options{Mode: client.ModeStandard, DSN: dsn})
	defer first.Close()
	second := client.MustOpen(client.Options{Mode: client.ModeStandard, DSN: dsn})
	defer second.Close()
	nsID := "test:source-race:" + uuid.NewString()
	writer := first.Namespace(nsID, namespace.ModeGeneral)
	var nodeID uuid.UUID
	for _, source := range []string{"primary", "source-b", "source-c"} {
		written, err := writer.Write(ctx, client.WriteRequest{Content: "Review key REV-91", SourceID: source, Dedup: true, Confidence: .8})
		if err != nil {
			t.Fatal(err)
		}
		nodeID = written.NodeID
	}
	start := make(chan struct{})
	errs := make(chan error, 2)
	at := time.Now().Add(time.Second)
	for _, item := range []struct {
		ns     *client.NamespaceHandle
		source string
	}{
		{first.Namespace(nsID, namespace.ModeGeneral), "source-b"},
		{second.Namespace(nsID, namespace.ModeGeneral), "source-c"},
	} {
		go func(ns *client.NamespaceHandle, source string) {
			<-start
			errs <- ns.RetractSourceAssertion(ctx, nodeID, source, "corrected", at)
		}(item.ns, item.source)
	}
	close(start)
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	for _, source := range []string{"source-b", "source-c"} {
		got, err := writer.Retrieve(ctx, client.RetrieveRequest{Text: "REV-91", ValidAt: at.Add(time.Second), KnownAt: at.Add(time.Second), IncludeSourceIDs: []string{source}})
		if err != nil || len(got) != 0 {
			t.Fatalf("%s still supports claim: %v %+v", source, err, got)
		}
	}
	got, err := writer.Retrieve(ctx, client.RetrieveRequest{Text: "REV-91", ValidAt: at.Add(time.Second), KnownAt: at.Add(time.Second), IncludeSourceIDs: []string{"primary"}})
	if err != nil || len(got) != 1 {
		t.Fatalf("primary support lost: %v %+v", err, got)
	}
}

func TestPostgresConcurrentCorroborationPreservesBothSources(t *testing.T) {
	dsn := os.Getenv("CONTEXTDB_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CONTEXTDB_TEST_POSTGRES_DSN is required")
	}
	ctx := context.Background()
	first := client.MustOpen(client.Options{Mode: client.ModeStandard, DSN: dsn})
	defer first.Close()
	second := client.MustOpen(client.Options{Mode: client.ModeStandard, DSN: dsn})
	defer second.Close()
	nsID := "test:corroboration-race:" + uuid.NewString()
	ns := first.Namespace(nsID, namespace.ModeGeneral)
	written, err := ns.Write(ctx, client.WriteRequest{Content: "Review key REV-92", SourceID: "primary", Dedup: true, Confidence: .8})
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	errs := make(chan error, 2)
	for _, item := range []struct {
		ns     *client.NamespaceHandle
		source string
	}{
		{ns, "source-b"}, {second.Namespace(nsID, namespace.ModeGeneral), "source-c"},
	} {
		go func(ns *client.NamespaceHandle, source string) {
			<-start
			result, err := ns.Write(ctx, client.WriteRequest{Content: "Review key REV-92", SourceID: source, Dedup: true, Confidence: .7})
			if err == nil && result.NodeID != written.NodeID {
				err = errors.New("concurrent corroboration created another node")
			}
			errs <- err
		}(item.ns, item.source)
	}
	close(start)
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	for _, source := range []string{"primary", "source-b", "source-c"} {
		got, err := ns.Retrieve(ctx, client.RetrieveRequest{Text: "REV-92", IncludeSourceIDs: []string{source}})
		if err != nil || len(got) != 1 {
			t.Fatalf("%s support missing: %v %+v", source, err, got)
		}
	}
}

func TestPostgresAtomicRetractionAuditRollsBackOnEdgeConflict(t *testing.T) {
	dsn := os.Getenv("CONTEXTDB_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CONTEXTDB_TEST_POSTGRES_DSN is required")
	}
	ctx := context.Background()
	db := client.MustOpen(client.Options{Mode: client.ModeStandard, DSN: dsn})
	defer db.Close()
	g, _, _, _ := db.Stores()
	atomic, ok := g.(store.AtomicNodeEdgeStore)
	if !ok {
		t.Fatal("Postgres graph lacks atomic node and edge updates")
	}
	ns := "test:atomic-audit:" + uuid.NewString()
	nodeID, edgeID := uuid.New(), uuid.New()
	base := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := g.UpsertNode(ctx, core.Node{ID: nodeID, Namespace: ns, Labels: []string{"Claim"}, Properties: map[string]any{"text": "original"}, ValidFrom: base, TxTime: base}); err != nil {
		t.Fatal(err)
	}
	if err := g.UpsertEdge(ctx, core.Edge{ID: edgeID, Namespace: "other:" + ns, Src: uuid.New(), Dst: uuid.New(), Type: "supports", Weight: 1, ValidFrom: base, TxTime: base}); err != nil {
		t.Fatal(err)
	}
	current, err := g.GetNode(ctx, ns, nodeID)
	if err != nil {
		t.Fatal(err)
	}
	updated := *current
	updated.Properties = map[string]any{"text": "corrected"}
	updated.TxTime = time.Now()
	conflicting := core.Edge{ID: edgeID, Namespace: ns, Src: nodeID, Dst: nodeID, Type: core.EdgeRetracted, Weight: 1, ValidFrom: base, TxTime: time.Now()}
	if written, err := atomic.UpsertNodeAndEdgeIfVersion(ctx, updated, current.Version, conflicting); err == nil || written {
		t.Fatalf("expected edge conflict rollback, got written=%v err=%v", written, err)
	}
	after, err := g.GetNode(ctx, ns, nodeID)
	if err != nil || after.Version != current.Version || after.Properties["text"] != "original" {
		t.Fatalf("node changed despite edge failure: %v %+v", err, after)
	}
	conflicting.ID = uuid.New()
	written, err := atomic.UpsertNodeAndEdgeIfVersion(ctx, updated, current.Version, conflicting)
	if err != nil || !written {
		t.Fatalf("valid atomic update: %v, written=%v", err, written)
	}
}

func TestPostgresStandardModeWriteRetrieveSmoke(t *testing.T) {
	dsn := os.Getenv("CONTEXTDB_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CONTEXTDB_TEST_POSTGRES_DSN is required")
	}
	ctx := context.Background()
	db := client.MustOpen(client.Options{
		Mode: client.ModeStandard,
		DSN:  dsn,
	})
	defer db.Close()

	ns := db.Namespace("test:postgres-integration:"+uuid.NewString(), namespace.ModeGeneral)
	validAt := time.Now().Add(-24 * time.Hour)
	knownBeforeWrite := time.Now()
	written, err := ns.Write(ctx, client.WriteRequest{
		Content:   "Postgres integration smoke verifies durable graph and vector paths",
		SourceID:  "ci:postgres",
		Labels:    []string{"Smoke"},
		Vector:    vec8(1),
		ValidFrom: validAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !written.Admitted {
		t.Fatalf("write was rejected: %s", written.Reason)
	}
	results, err := ns.Retrieve(ctx, client.RetrieveRequest{
		Text:   "durable graph vector paths",
		Vector: vec8(1),
		TopK:   1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 || results[0].Node.ID != written.NodeID {
		t.Fatalf("retrieve did not return written node: got %d results", len(results))
	}
	before, err := ns.Retrieve(ctx, client.RetrieveRequest{
		Vector: vec8(1), TopK: 1, ValidAt: validAt.Add(time.Hour), KnownAt: knownBeforeWrite,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != 0 {
		t.Fatalf("late-arriving fact leaked into pre-write knowledge view: %d results", len(before))
	}
	after, err := ns.Retrieve(ctx, client.RetrieveRequest{
		Vector: vec8(1), TopK: 1, ValidAt: validAt.Add(time.Hour), KnownAt: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != 1 || after[0].Node.ID != written.NodeID {
		t.Fatalf("late-arriving fact missing from post-write knowledge view: %d results", len(after))
	}
}

func TestPostgresReviewLeaseExclusiveAndReleased(t *testing.T) {
	dsn := os.Getenv("CONTEXTDB_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CONTEXTDB_TEST_POSTGRES_DSN is required")
	}
	ctx := context.Background()
	first := client.MustOpen(client.Options{Mode: client.ModeStandard, DSN: dsn})
	defer first.Close()
	second := client.MustOpen(client.Options{Mode: client.ModeStandard, DSN: dsn})
	defer second.Close()
	firstGraph, _, _, _ := first.Stores()
	secondGraph, _, _, _ := second.Stores()
	firstLease := firstGraph.(store.ReviewLeaseStore)
	secondLease := secondGraph.(store.ReviewLeaseStore)
	release, err := firstLease.AcquireReviewLease(ctx, "test:review-lease")
	if err != nil {
		t.Fatal(err)
	}
	_, err = secondLease.AcquireReviewLease(ctx, "test:review-lease")
	if !errors.Is(err, store.ErrReviewLeaseBusy) {
		t.Fatalf("expected busy lease, got %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	release, err = secondLease.AcquireReviewLease(ctx, "test:review-lease")
	if err != nil {
		t.Fatal(err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
}

func TestPostgresHNSWIndexCreationAndSearch(t *testing.T) {
	dsn := os.Getenv("CONTEXTDB_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CONTEXTDB_TEST_POSTGRES_DSN is required")
	}
	ctx := context.Background()
	db := client.MustOpen(client.Options{
		Mode:             client.ModeStandard,
		DSN:              dsn,
		PostgresHNSWDims: 8,
	})
	defer db.Close()

	nsName := "pg-hnsw-" + uuid.NewString()[:8]
	ns := db.Namespace(nsName, namespace.ModeGeneral)
	target, err := ns.Write(ctx, client.WriteRequest{
		Content:  "HNSW cosine search verification claim",
		SourceID: "ops",
		Vector:   vec8(2),
	})
	if err != nil {
		t.Fatalf("write target: %v", err)
	}
	if _, err := ns.Write(ctx, client.WriteRequest{
		Content:  "Unrelated decoy vector",
		SourceID: "ops",
		Vector:   vec8(5),
	}); err != nil {
		t.Fatalf("write decoy: %v", err)
	}

	results, err := ns.Retrieve(ctx, client.RetrieveRequest{
		Vector: vec8(2),
		TopK:   2,
	})
	if err != nil {
		t.Fatalf("retrieve via HNSW path: %v", err)
	}
	if len(results) == 0 || results[0].Node.ID != target.NodeID {
		t.Fatalf("expected target %s first, got %+v", target.NodeID, results)
	}

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pgxpool: %v", err)
	}
	defer pool.Close()

	var idxDef string
	if err := pool.QueryRow(ctx, `SELECT indexdef FROM pg_indexes WHERE indexname = 'idx_vector_entries_embedding_hnsw_8'`).Scan(&idxDef); err != nil {
		t.Fatalf("expected HNSW index in pg_indexes: %v", err)
	}
	if !strings.Contains(strings.ToLower(idxDef), "using hnsw") {
		t.Fatalf("unexpected indexdef: %s", idxDef)
	}

	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire conn: %v", err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "SET enable_seqscan = off"); err != nil {
		t.Fatalf("disable seqscan: %v", err)
	}
	defer conn.Exec(ctx, "RESET enable_seqscan")

	rows, err := conn.Query(ctx, `
		EXPLAIN SELECT id FROM vector_entries
		WHERE embedding IS NOT NULL AND vector_dims(embedding) = 8
		ORDER BY (embedding::vector(8)) <=> '[0,0,1,0,0,0,0,0]'::vector(8)
		LIMIT 5
	`)
	if err != nil {
		t.Fatalf("explain hnsw: %v", err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(line + "\n")
	}
	if !strings.Contains(plan.String(), "idx_vector_entries_embedding_hnsw_8") {
		t.Fatalf("expected planner to use HNSW index, got plan:\n%s", plan.String())
	}
}

func TestPostgresMultiReplicaSupervisorLease(t *testing.T) {
	dsn := os.Getenv("CONTEXTDB_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CONTEXTDB_TEST_POSTGRES_DSN is required")
	}
	ctx := context.Background()
	first := client.MustOpen(client.Options{Mode: client.ModeStandard, DSN: dsn})
	defer first.Close()
	second := client.MustOpen(client.Options{Mode: client.ModeStandard, DSN: dsn})
	defer second.Close()

	nsName := "pg-sup-" + uuid.NewString()[:8]
	g1, _, _, _ := first.Stores()
	g2, v2, _, l2 := second.Stores()

	release, err := g1.(store.ReviewLeaseStore).AcquireReviewLease(ctx, "worker:consolidation:"+nsName)
	if err != nil {
		t.Fatalf("replica 1 lease: %v", err)
	}
	defer release()

	reg := observe.NewRegistry()
	sup := compact.NewSupervisor(g2, v2, l2, compact.SupervisorConfig{
		Namespaces:            []string{nsName},
		ConsolidationInterval: time.Minute,
		RecallInterval:        -1,
		CompactionInterval:    -1,
		Registry:              reg,
	}, nil)
	sup.RunOnce(ctx)

	var metricsBuf strings.Builder
	reg.WritePrometheusText(&metricsBuf)
	if !strings.Contains(metricsBuf.String(), "contextdb_worker_lease_skipped_total 1") {
		t.Fatalf("expected replica 2 to skip leased cycle, metrics:\n%s", metricsBuf.String())
	}
}

func TestPostgresFaultInjectionRecovery(t *testing.T) {
	dsn := os.Getenv("CONTEXTDB_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CONTEXTDB_TEST_POSTGRES_DSN is required")
	}
	ctx := context.Background()
	db := client.MustOpen(client.Options{Mode: client.ModeStandard, DSN: dsn, MaxOpenConns: 4})
	defer db.Close()

	nsName := "pg-fault-" + uuid.NewString()[:8]
	ns := db.Namespace(nsName, namespace.ModeGeneral)

	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := ns.Write(canceledCtx, client.WriteRequest{
		Content:  "should not commit on canceled context",
		SourceID: "fault-test",
		Vector:   vec8(0),
	}); err == nil {
		t.Fatal("expected error on canceled context write")
	}

	shortCtx, shortCancel := context.WithTimeout(ctx, 1*time.Nanosecond)
	time.Sleep(1 * time.Millisecond)
	_, err := ns.Retrieve(shortCtx, client.RetrieveRequest{Vector: vec8(0), TopK: 5})
	shortCancel()
	if err == nil {
		t.Fatal("expected timeout error on expired deadline")
	}

	written, err := ns.Write(ctx, client.WriteRequest{
		Content:  "post-fault recovery verified",
		SourceID: "fault-test",
		Vector:   vec8(3),
	})
	if err != nil {
		t.Fatalf("write after faults: %v", err)
	}
	got, err := ns.Retrieve(ctx, client.RetrieveRequest{Vector: vec8(3), TopK: 5})
	if err != nil || len(got) != 1 || got[0].Node.ID != written.NodeID {
		t.Fatalf("retrieve after faults failed: err=%v got=%+v", err, got)
	}
}

func TestPostgresBranchOverlayAndAuditChain(t *testing.T) {
	dsn := os.Getenv("CONTEXTDB_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CONTEXTDB_TEST_POSTGRES_DSN is required")
	}
	ctx := context.Background()
	db := client.MustOpen(client.Options{Mode: client.ModeStandard, DSN: dsn})
	defer db.Close()

	nsName := "pg-branch-" + uuid.NewString()[:8]
	base := db.Namespace(nsName, namespace.ModeBeliefSystem)
	branch := base.Branch("agent-1")

	if _, err := branch.Write(ctx, client.WriteRequest{
		Content:    "Postgres branch staged claim with provenance",
		SourceID:   "agent-1",
		Confidence: 0.9,
		Vector:     vec8(6),
		Provenance: &core.Provenance{
			AgentID:      "agent-1",
			SessionID:    "sess-pg",
			ToolCallID:   "call-42",
			PromptSHA256: "deadbeef",
			SourceURL:    "https://docs.example.com/pg",
		},
	}); err != nil {
		t.Fatalf("branch write: %v", err)
	}

	prom, err := branch.Promote(ctx, client.BranchPromoteOptions{Actor: "ci", Reason: "verified"})
	if err != nil || !prom.Promoted || prom.PromotedCount != 1 {
		t.Fatalf("branch promote failed: err=%v res=%+v", err, prom)
	}

	_, _, _, evlog := db.Stores()
	report, err := store.VerifyAuditChain(ctx, evlog, nsName)
	if err != nil || !report.Valid || report.ChainedEvents < 1 {
		t.Fatalf("VerifyAuditChain failed on Postgres: err=%v rep=%+v", err, report)
	}
}

func TestPostgresEnvelopeEncryptionHidesPlaintextInRawRows(t *testing.T) {
	dsn := os.Getenv("CONTEXTDB_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CONTEXTDB_TEST_POSTGRES_DSN is required")
	}
	ctx := context.Background()
	masterKey := "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	db := client.MustOpen(client.Options{
		Mode:         client.ModeStandard,
		DSN:          dsn,
		KMSMasterKey: masterKey,
	})
	defer db.Close()

	nsName := "acme/pg-enc-" + uuid.NewString()[:8]
	ns := db.Namespace(nsName, namespace.ModeGeneral)
	secret := "SECRET-PG-SSN-555-0199"
	res, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Confidential row " + secret,
		SourceID:   "ehr-pg",
		Properties: map[string]any{"patient_email": "pg-secret@example.test"},
		Vector:     vec8(3),
	})
	if err != nil || !res.Admitted {
		t.Fatalf("encrypted write failed: err=%v res=%+v", err, res)
	}

	// Query through encrypted DB returns decrypted content.
	got, err := ns.Retrieve(ctx, client.RetrieveRequest{Vector: vec8(3), TopK: 1})
	if err != nil || len(got) != 1 || got[0].Node.Properties["text"] != "Confidential row "+secret {
		t.Fatalf("decrypted retrieve mismatch: err=%v got=%+v", err, got)
	}

	// Direct SQL inspection of raw Postgres nodes.properties must NOT expose plaintext.
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("open raw pg pool: %v", err)
	}
	defer pool.Close()
	var rawProps string
	err = pool.QueryRow(ctx, `SELECT properties::text FROM nodes WHERE namespace = $1 AND id = $2 LIMIT 1`, nsName, res.NodeID).Scan(&rawProps)
	if err != nil {
		t.Fatalf("query raw properties: %v", err)
	}
	if strings.Contains(rawProps, secret) || strings.Contains(rawProps, "pg-secret@example.test") {
		t.Fatalf("raw Postgres row leaked plaintext properties: %s", rawProps)
	}
	if !strings.Contains(rawProps, `"_enc"`) {
		t.Fatalf("expected _enc envelope in raw Postgres row, got: %s", rawProps)
	}

	// Online DEK rotation on Postgres bumps envelope kv -> 2 while keeping row decryptable.
	graph, _, _, _ := db.Stores()
	encGraph := graph.(*store.EncryptedGraphStore)
	rot, err := encGraph.RotateTenantDEK(ctx, "acme", []string{nsName})
	if err != nil || rot.NewVersion != 2 || rot.Reencrypted < 1 {
		t.Fatalf("Postgres DEK rotation failed: err=%v rot=%+v", err, rot)
	}
	gotAfter, err := ns.Retrieve(ctx, client.RetrieveRequest{Vector: vec8(3), TopK: 1})
	if err != nil || len(gotAfter) != 1 || gotAfter[0].Node.Properties["text"] != "Confidential row "+secret {
		t.Fatalf("retrieve after Postgres DEK rotation failed: err=%v got=%+v", err, gotAfter)
	}
}
