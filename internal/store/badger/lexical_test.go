package badger

import (
	"context"
	"fmt"
	"testing"
	"time"

	badgerdb "github.com/dgraph-io/badger/v4"
	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store"
)

func TestBadgerLexicalIndexParityAndBackfill(t *testing.T) {
	opts := badgerdb.DefaultOptions(t.TempDir()).WithLogger(nil)
	db, err := badgerdb.Open(opts)
	if err != nil {
		t.Fatalf("open badger: %v", err)
	}
	defer db.Close()

	g := NewGraphStore(db)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	id1 := uuid.New()
	id2 := uuid.New()
	id3 := uuid.New()

	nodes := []core.Node{
		{ID: id1, Namespace: "ops", Labels: []string{"Runbook"}, Properties: map[string]any{"content": "Kubernetes blue-green rollout for ticket INC-4021"}, ValidFrom: now.Add(-2 * time.Hour), TxTime: now.Add(-2 * time.Hour), Confidence: 0.9},
		{ID: id2, Namespace: "ops", Labels: []string{"Policy"}, Properties: map[string]any{"content": "Canary deploy gate requires two approvals"}, ValidFrom: now.Add(-1 * time.Hour), TxTime: now.Add(-1 * time.Hour), Confidence: 0.8},
		{ID: id3, Namespace: "ops", Labels: []string{"Note"}, Properties: map[string]any{"content": "Go 1.25 runtime upgrade scheduled"}, ValidFrom: now.Add(-30 * time.Minute), TxTime: now.Add(-30 * time.Minute), Confidence: 0.7},
	}
	for _, n := range nodes {
		if err := g.UpsertNode(ctx, n); err != nil {
			t.Fatalf("UpsertNode: %v", err)
		}
	}

	// Update id1 with new wording to verify historical KnownAt searches still match v1.
	v2 := nodes[0]
	v2.Properties = map[string]any{"content": "Postgres failover checklist updated"}
	v2.ValidFrom = now.Add(-10 * time.Minute)
	v2.TxTime = now.Add(-10 * time.Minute)
	if err := g.UpsertNode(ctx, v2); err != nil {
		t.Fatalf("UpsertNode v2: %v", err)
	}

	// Simulate pre-v1.1.0 database by wiping lex/ and lex-ready/ keys so lazy backfill runs.
	if err := db.DropPrefix([]byte(prefixLexTrigram), []byte(prefixLexReady)); err != nil {
		t.Fatalf("DropPrefix: %v", err)
	}

	// Substring + identifier query against historical v1 time.
	histRes, err := g.SearchText(ctx, store.TextQuery{
		Namespace: "ops",
		Text:      "kube INC-4021",
		TopK:      5,
		ValidAt:   now.Add(-90 * time.Minute),
		KnownAt:   now.Add(-90 * time.Minute),
	})
	if err != nil {
		t.Fatalf("SearchText historical: %v", err)
	}
	if len(histRes) != 1 || histRes[0].Node.ID != id1 {
		t.Fatalf("historical lexical mismatch: %+v", histRes)
	}

	// Current query should find v2 wording and NOT stale v1 wording.
	curRes, err := g.SearchText(ctx, store.TextQuery{
		Namespace: "ops",
		Text:      "failover checklist",
		TopK:      5,
		ValidAt:   now,
		KnownAt:   now,
	})
	if err != nil || len(curRes) != 1 || curRes[0].Node.ID != id1 {
		t.Fatalf("current lexical mismatch: err=%v res=%+v", err, curRes)
	}

	// Short 2-char term query falls back cleanly without losing matches.
	shortRes, err := g.SearchText(ctx, store.TextQuery{
		Namespace: "ops",
		Text:      "go",
		TopK:      5,
		ValidAt:   now,
		KnownAt:   now,
	})
	if err != nil || len(shortRes) != 1 || shortRes[0].Node.ID != id3 {
		t.Fatalf("short-term fallback mismatch: err=%v res=%+v", err, shortRes)
	}
}

func BenchmarkBadgerLexicalSearch2000(b *testing.B) {
	opts := badgerdb.DefaultOptions(b.TempDir()).WithLogger(nil)
	db, err := badgerdb.Open(opts)
	if err != nil {
		b.Fatalf("open badger: %v", err)
	}
	defer db.Close()

	g := NewGraphStore(db)
	ctx := context.Background()
	now := time.Now().UTC()
	for i := 0; i < 2000; i++ {
		content := fmt.Sprintf("ordinary document payload number %d about general software engineering", i)
		if i == 1337 {
			content = "needle incident INC-99812 pgvector hnsw rollout verification"
		}
		if err := g.UpsertNode(ctx, core.Node{
			ID:         uuid.New(),
			Namespace:  "bench",
			Properties: map[string]any{"content": content},
			ValidFrom:  now.Add(-time.Minute),
			TxTime:     now.Add(-time.Minute),
			Confidence: 0.9,
		}); err != nil {
			b.Fatalf("UpsertNode: %v", err)
		}
	}
	q := store.TextQuery{Namespace: "bench", Text: "INC-99812 rollout", TopK: 5, ValidAt: now, KnownAt: now}
	if res, err := g.SearchText(ctx, q); err != nil || len(res) != 1 {
		b.Fatalf("warmup failed: err=%v len=%d", err, len(res))
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := g.SearchText(ctx, q)
		if err != nil || len(res) != 1 {
			b.Fatalf("SearchText failed: err=%v len=%d", err, len(res))
		}
	}
}
