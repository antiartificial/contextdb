package client

import (
	"context"
	"testing"

	"github.com/antiartificial/contextdb/internal/namespace"
)

func TestVirtualReadViewWeightedAndBudgeted(t *testing.T) {
	ctx := context.Background()
	db, err := Open(Options{VectorDimensions: 4})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	globalNS := db.Namespace("org-global", namespace.ModeGeneral)
	teamNS := db.Namespace("team-payments", namespace.ModeGeneral)
	sessionNS := db.Namespace("session-42", namespace.ModeAgentMemory)

	if _, err := globalNS.Write(ctx, WriteRequest{
		Content:    "Default deployment strategy is rolling update across regions",
		SourceID:   "org-handbook",
		Confidence: 0.9,
		Vector:     []float32{1, 0, 0, 0},
	}); err != nil {
		t.Fatalf("write global: %v", err)
	}
	if _, err := teamNS.Write(ctx, WriteRequest{
		Content:    "Payments deployment strategy uses blue-green cutover with canary soak",
		SourceID:   "team-runbook",
		Confidence: 0.9,
		Vector:     []float32{1, 0, 0, 0},
	}); err != nil {
		t.Fatalf("write team: %v", err)
	}
	if _, err := sessionNS.Write(ctx, WriteRequest{
		Content:    "Current session prefers verbose deployment verification logs",
		SourceID:   "session-agent",
		Confidence: 0.85,
		Vector:     []float32{0.9, 0.1, 0, 0},
	}); err != nil {
		t.Fatalf("write session: %v", err)
	}

	view := db.View(
		ViewLayer{Namespace: "team-payments", Weight: 1.5, Mode: namespace.ModeGeneral},
		ViewLayer{Namespace: "org-global", Weight: 1.0, Mode: namespace.ModeGeneral},
		ViewLayer{Namespace: "session-42", Weight: 0.8, Mode: namespace.ModeAgentMemory},
	)

	results, err := view.Retrieve(ctx, RetrieveRequest{
		Text:   "deployment strategy",
		Vector: []float32{1, 0, 0, 0},
		TopK:   3,
	})
	if err != nil {
		t.Fatalf("view retrieve: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("expected 3 results across layers, got %d", len(results))
	}
	if results[0].LayerNamespace != "team-payments" {
		t.Fatalf("expected weighted team-payments layer first, got %q (score=%.4f vs %.4f)", results[0].LayerNamespace, results[0].Score, results[1].Score)
	}
	if results[0].LayerWeight != 1.5 || results[0].Score <= results[0].RawScore {
		t.Fatalf("expected layer weight 1.5 applied to score, got %+v", results[0])
	}

	budgeted, err := view.RetrieveBudgeted(ctx, RetrieveRequest{
		Text:      "deployment strategy",
		Vector:    []float32{1, 0, 0, 0},
		TopK:      3,
		MaxTokens: 15,
	})
	if err != nil {
		t.Fatalf("view retrieve budgeted: %v", err)
	}
	if budgeted.TokenBudget != 15 || !budgeted.Truncated || budgeted.OmittedCount == 0 {
		t.Fatalf("expected budgeted truncation, got %+v", budgeted)
	}
}
