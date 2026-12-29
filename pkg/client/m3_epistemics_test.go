package client_test

import (
	"context"
	"testing"
	"time"

	"github.com/antiartificial/contextdb/internal/compact"
	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/retrieval"
	"github.com/antiartificial/contextdb/internal/store"
	"github.com/antiartificial/contextdb/pkg/client"
	"github.com/google/uuid"
)

func TestM3_DefaultWriteDoesNotSquareCredibilityAndPersistsMetadata(t *testing.T) {
	db := client.MustOpen(client.Options{})
	defer db.Close()
	ctx := context.Background()
	ns := db.Namespace("cred-check", "")
	until := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)

	res, err := ns.Write(ctx, client.WriteRequest{
		Content:       "neutral source claim",
		SourceID:      "new-analyst",
		MemType:       core.MemorySemantic,
		EpistemicType: "fact",
		ValidUntil:    &until,
	})
	if err != nil || !res.Admitted {
		t.Fatalf("write failed: %+v, %v", res, err)
	}
	node, err := ns.GetNode(ctx, res.NodeID)
	if err != nil || node == nil {
		t.Fatalf("get node: %v", err)
	}
	if node.Confidence != 0.5 {
		t.Fatalf("neutral source confidence = %.3f, want 0.500 (must not square to 0.25)", node.Confidence)
	}
	if node.Properties["mem_type"] != string(core.MemorySemantic) {
		t.Fatalf("mem_type not persisted: %+v", node.Properties)
	}
	if node.ValidUntil == nil || !node.ValidUntil.Equal(until) {
		t.Fatalf("valid_until = %v, want %v", node.ValidUntil, until)
	}
}

func TestM3_GDPRErasureDeletesVectorsAndScrubsPII(t *testing.T) {
	db := client.MustOpen(client.Options{DataDir: t.TempDir()})
	defer db.Close()
	ctx := context.Background()
	ns := db.Namespace("gdpr-ns", "")
	vec := []float32{0.8, 0.6, 0, 0}

	res, err := ns.Write(ctx, client.WriteRequest{
		Content:  "user alice@example.com private SSN 123-45-6789",
		SourceID: "user:alice",
		Vector:   vec,
	})
	if err != nil || !res.Admitted {
		t.Fatalf("seed write: %+v, %v", res, err)
	}
	graph, vecs, kv, log := db.Stores()
	proc := compact.NewGDPRProcessor(graph, vecs, kv, log)
	rep, err := proc.ProcessErasure(ctx, compact.ErasureRequest{
		Namespace: "gdpr-ns",
		SourceID:  "user:alice",
		Reason:    "RTBF",
	})
	if err != nil {
		t.Fatalf("gdpr erase: %v", err)
	}
	if rep.NodesRetracted != 1 || rep.VectorsDeleted != 1 {
		t.Fatalf("unexpected erasure counts: %+v", rep)
	}

	// Vector search must return 0 results after deletion.
	hits, err := vecs.Search(ctx, store.VectorQuery{Namespace: "gdpr-ns", Vector: vec, TopK: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 {
		t.Fatalf("expected 0 vectors remaining after GDPR erasure, got %d", len(hits))
	}

	// Latest node version must have scrubbed PII.
	latest, err := graph.GetNode(ctx, "gdpr-ns", res.NodeID)
	if err != nil || latest == nil {
		t.Fatalf("get latest: %v", err)
	}
	if _, hasText := latest.Properties["text"]; hasText {
		t.Fatalf("PII text remained on latest node after GDPR erasure: %+v", latest.Properties)
	}
}

func TestM3_CanonicalDerivedFromWorksForNarrativeProvenanceAndCascade(t *testing.T) {
	db := client.MustOpen(client.Options{})
	defer db.Close()
	ctx := context.Background()
	graph, _, _, _ := db.Stores()
	ns := "derived-ns"
	now := time.Now()

	source := core.Node{ID: uuid.New(), Namespace: ns, Properties: map[string]any{"text": "raw observation"}, ValidFrom: now, TxTime: now}
	summary := core.Node{ID: uuid.New(), Namespace: ns, Properties: map[string]any{"text": "derived summary"}, ValidFrom: now, TxTime: now}
	_ = graph.UpsertNode(ctx, source)
	_ = graph.UpsertNode(ctx, summary)
	// Canonical: summary --derives_from--> source.
	_ = graph.UpsertEdge(ctx, core.Edge{
		ID: uuid.New(), Namespace: ns, Src: summary.ID, Dst: source.ID,
		Type: core.EdgeDerivedFrom, Weight: 1.0, ValidFrom: now, TxTime: now,
	})

	if depth := retrieval.ComputeProvenanceDepth(ctx, graph, ns, summary.ID, 5); depth != 1 {
		t.Fatalf("provenance depth = %d, want 1", depth)
	}
	rep, err := retrieval.NewNarrativeFormatter(graph, nil).Explain(ctx, ns, summary.ID)
	if err != nil || len(rep.Provenance) != 1 || rep.Provenance[0].NodeID != source.ID {
		t.Fatalf("narrative provenance = %+v, err=%v", rep, err)
	}
	retractRes, err := compact.NewBulkRetractor(graph).CascadeRetract(ctx, ns, source.ID, "source retracted", 5)
	if err != nil || retractRes.NodesRetracted != 2 {
		t.Fatalf("cascade retract from source = %+v, err=%v", retractRes, err)
	}
}
