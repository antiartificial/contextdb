package store_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store"
)

func TestBM25RanksRareConciseMatchesAboveLongNoisyDocs(t *testing.T) {
	now := time.Now().UTC()
	rareConcise := core.Node{
		ID:         uuid.New(),
		Namespace:  "ops",
		Properties: map[string]any{"text": "pgvector HNSW index latency tuning"},
		ValidFrom:  now.Add(-time.Hour),
	}
	longCommon := core.Node{
		ID:        uuid.New(),
		Namespace: "ops",
		Properties: map[string]any{
			"text": "general latency report with lots of unrelated filler words about dashboards alerts tickets schedules and latency summaries across teams",
		},
		ValidFrom: now.Add(-time.Hour),
	}
	common2 := core.Node{
		ID:         uuid.New(),
		Namespace:  "ops",
		Properties: map[string]any{"text": "weekly latency review notes for frontend"},
		ValidFrom:  now.Add(-time.Hour),
	}

	ranked := store.RankTextCandidates([]core.Node{longCommon, common2, rareConcise}, store.TextQuery{
		Namespace: "ops",
		Text:      "hnsw latency",
		TopK:      3,
		ValidAt:   now,
	})
	if len(ranked) != 3 {
		t.Fatalf("expected 3 BM25 results, got %d", len(ranked))
	}
	if ranked[0].Node.ID != rareConcise.ID {
		t.Fatalf("expected rare concise HNSW doc ranked #1, got %q (score=%.3f)", ranked[0].Node.Properties["text"], ranked[0].Score)
	}
	if ranked[0].Score <= ranked[1].Score {
		t.Fatalf("expected strictly higher BM25 score for #1 (%.3f <= %.3f)", ranked[0].Score, ranked[1].Score)
	}
}
