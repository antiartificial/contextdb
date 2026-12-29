package advanced_test

import (
	"context"
	"testing"

	"github.com/antiartificial/contextdb/pkg/advanced"
	"github.com/antiartificial/contextdb/pkg/client"
)

func TestAdvancedDSLAndEpistemicsSmoke(t *testing.T) {
	q, err := advanced.ParseQuery(`search "deploy" | where confidence >= 0.8 | top 5`)
	if err != nil {
		t.Fatalf("ParseQuery: %v", err)
	}
	req := advanced.ToRetrieveRequest(q)
	if req.Text != "deploy" || req.TopK != 5 {
		t.Fatalf("unexpected RetrieveRequest: %+v", req)
	}

	cql, err := advanced.ParseCQL(`FIND "policy" EXCLUDE SOURCES "bad-src" LIMIT 3`)
	if err != nil {
		t.Fatalf("ParseCQL: %v", err)
	}
	cqlReq := advanced.ToRetrieveRequest(cql)
	if len(cqlReq.ExcludeSourceIDs) != 1 || cqlReq.ExcludeSourceIDs[0] != "bad-src" {
		t.Fatalf("unexpected ExcludeSourceIDs: %+v", cqlReq.ExcludeSourceIDs)
	}

	filtered := advanced.FilterClientResults([]client.Result{
		{Node: advanced.Node{Properties: map[string]any{"content": "keep"}, Confidence: 0.9}},
		{Node: advanced.Node{Properties: map[string]any{"content": "drop"}, Confidence: 0.4}},
	}, q)
	if len(filtered) != 1 || filtered[0].Node.Confidence != 0.9 {
		t.Fatalf("FilterClientResults mismatch: %+v", filtered)
	}

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()
	graph, vecs, kv, log := db.Stores()

	if advanced.NewNarrativeFormatter(graph, vecs) == nil ||
		advanced.NewGapDetector(graph, vecs) == nil ||
		advanced.NewActiveLearner(graph) == nil ||
		advanced.NewBulkRetractor(graph) == nil ||
		advanced.NewGDPRProcessor(graph, vecs, kv, log) == nil ||
		advanced.NewConflictDetector(graph) == nil {
		t.Fatal("expected non-nil advanced constructors")
	}

	if _, err := advanced.ComputeBeliefDiff(context.Background(), graph, "smoke", nil); err != nil {
		t.Fatalf("ComputeBeliefDiff: %v", err)
	}

	if got := advanced.MeanCredibility(2, 2); got != 0.5 {
		t.Fatalf("MeanCredibility(2, 2) = %v, want 0.5", got)
	}
	if brier := advanced.BrierScore([]advanced.PredictionOutcome{{Predicted: 1, Actual: 1}}); brier != 0 {
		t.Fatalf("BrierScore = %v, want 0", brier)
	}
}
