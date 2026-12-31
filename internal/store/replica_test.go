package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store"
	memstore "github.com/antiartificial/contextdb/internal/store/memory"
)

func TestReadReplicaRouterSplitsReadsAndWrites(t *testing.T) {
	ctx := context.Background()
	primaryG := memstore.NewGraphStore()
	replicaG := memstore.NewGraphStore()
	routerG := store.NewReadReplicaGraphStore(primaryG, replicaG)

	idPrimary := uuid.New()
	if err := routerG.UpsertNode(ctx, core.Node{
		ID: idPrimary, Namespace: "ops", Properties: map[string]any{"text": "written to primary"},
		ValidFrom: time.Now().UTC(), TxTime: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	// Primary received the write; replica (isolated in this test) did not.
	if got, _ := primaryG.GetNode(ctx, "ops", idPrimary); got == nil {
		t.Fatalf("expected write routed to primary")
	}
	if got, _ := routerG.GetNode(ctx, "ops", idPrimary); got != nil {
		t.Fatalf("expected read routed to replica (should not see un-replicated primary row)")
	}

	// Seed replica and verify read comes from replica.
	idReplica := uuid.New()
	_ = replicaG.UpsertNode(ctx, core.Node{
		ID: idReplica, Namespace: "ops", Properties: map[string]any{"text": "served from replica"},
		ValidFrom: time.Now().UTC(), TxTime: time.Now().UTC(),
	})
	if got, err := routerG.GetNode(ctx, "ops", idReplica); err != nil || got == nil || got.Properties["text"] != "served from replica" {
		t.Fatalf("expected GetNode served from replica, err=%v got=%+v", err, got)
	}

	// Vector router splits Index (primary) and Search (replica).
	primaryV := memstore.NewVectorIndex()
	replicaV := memstore.NewVectorIndex()
	replicaV.RegisterNode(core.Node{ID: idReplica, Namespace: "ops", Properties: map[string]any{"text": "served from replica"}, ValidFrom: time.Now().UTC().Add(-time.Minute)})
	routerV := store.NewReadReplicaVectorIndex(primaryV, replicaV)
	_ = routerV.Index(ctx, core.VectorEntry{ID: uuid.New(), NodeID: &idPrimary, Namespace: "ops", Vector: []float32{1, 0, 0, 0}})
	_ = replicaV.Index(ctx, core.VectorEntry{ID: uuid.New(), NodeID: &idReplica, Namespace: "ops", Vector: []float32{0, 1, 0, 0}})

	res, err := routerV.Search(ctx, store.VectorQuery{Namespace: "ops", Vector: []float32{0, 1, 0, 0}, TopK: 5})
	if err != nil || len(res) != 1 {
		t.Fatalf("expected vector Search served from replica, err=%v len=%d", err, len(res))
	}
}
