package badger_test

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store"
	badgerstore "github.com/antiartificial/contextdb/internal/store/badger"
)

func TestInt8ScalarQuantizationPreservesCosineAndBadgerSearch(t *testing.T) {
	a := []float32{0.81, -0.22, 0.45, 0.12, -0.67, 0.33, 0.05, 0.91}
	b := []float32{0.78, -0.19, 0.48, 0.10, -0.64, 0.35, 0.04, 0.89}
	exact := core.CosineSimilarity(a, b)
	qv := badgerstore.QuantizeInt8(a)
	approx := qv.CosineWithFloat32(b)
	if math.Abs(exact-approx) > 0.01 {
		t.Fatalf("quantized cosine drifted too far: exact=%.5f approx=%.5f", exact, approx)
	}

	// Verify Badger VectorIndex with QuantizeInt8=true ranks the closest vector #1.
	bdb, err := badgerstore.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer bdb.Close()

	vi := badgerstore.NewVectorIndex(bdb.Inner(), badgerstore.HNSWConfig{QuantizeInt8: true})
	n1, n2 := uuid.New(), uuid.New()
	now := time.Now().UTC()
	vi.RegisterNode(core.Node{ID: n1, Namespace: "edge", Properties: map[string]any{"text": "target"}, ValidFrom: now.Add(-time.Minute)})
	vi.RegisterNode(core.Node{ID: n2, Namespace: "edge", Properties: map[string]any{"text": "other"}, ValidFrom: now.Add(-time.Minute)})
	_ = vi.Index(context.Background(), core.VectorEntry{ID: uuid.New(), NodeID: &n1, Namespace: "edge", Vector: a})
	_ = vi.Index(context.Background(), core.VectorEntry{ID: uuid.New(), NodeID: &n2, Namespace: "edge", Vector: []float32{-1, 1, -1, 1, 1, -1, 1, -1}})

	res, err := vi.Search(context.Background(), store.VectorQuery{Namespace: "edge", Vector: b, TopK: 2})
	if err != nil || len(res) == 0 || res[0].Node.ID != n1 {
		t.Fatalf("quantized Badger HNSW search mismatch: err=%v res=%+v", err, res)
	}
}
