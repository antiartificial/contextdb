package store_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store"
	memstore "github.com/antiartificial/contextdb/internal/store/memory"
)

func TestLagAwareReadReplicaRoutesByReplicationLag(t *testing.T) {
	ctx := context.Background()
	primary := memstore.NewGraphStore()
	replica := memstore.NewGraphStore()

	nodeID := uuid.New()
	now := time.Now().UTC()
	primaryNode := core.Node{
		ID:         nodeID,
		Namespace:  "prod",
		Labels:     []string{"Fact"},
		Properties: map[string]any{"text": "primary-fresh"},
		ValidFrom:  now,
		TxTime:     now,
		Version:    2,
	}
	replicaNode := core.Node{
		ID:         nodeID,
		Namespace:  "prod",
		Labels:     []string{"Fact"},
		Properties: map[string]any{"text": "replica-cached"},
		ValidFrom:  now,
		TxTime:     now,
		Version:    1,
	}
	if err := primary.UpsertNode(ctx, primaryNode); err != nil {
		t.Fatal(err)
	}
	if err := replica.UpsertNode(ctx, replicaNode); err != nil {
		t.Fatal(err)
	}

	var currentLag atomic.Int64
	var failProbe atomic.Bool
	currentLag.Store(int64(250 * time.Millisecond))

	monitor := store.NewReplicaLagMonitor(func(context.Context) (time.Duration, error) {
		if failProbe.Load() {
			return 0, errors.New("replica timeout")
		}
		return time.Duration(currentLag.Load()), nil
	}, store.ReplicaLagConfig{
		MaxLag:        2 * time.Second,
		ProbeInterval: time.Nanosecond,
	})

	gs := store.NewLagAwareReadReplicaGraphStore(primary, replica, monitor)

	// 1. Healthy replica serves read.
	got, err := gs.GetNode(ctx, "prod", nodeID)
	if err != nil || got == nil || got.Properties["text"] != "replica-cached" {
		t.Fatalf("expected replica read when lag=250ms, got %+v err=%v", got, err)
	}

	// 2. Lag spike above MaxLag fails over to primary automatically.
	currentLag.Store(int64(6 * time.Second))
	got, err = gs.GetNode(ctx, "prod", nodeID)
	if err != nil || got == nil || got.Properties["text"] != "primary-fresh" {
		t.Fatalf("expected primary fallback when lag=6s, got %+v err=%v", got, err)
	}

	// 3. Probe error also fails over to primary.
	currentLag.Store(int64(100 * time.Millisecond))
	failProbe.Store(true)
	got, err = gs.GetNode(ctx, "prod", nodeID)
	if err != nil || got == nil || got.Properties["text"] != "primary-fresh" {
		t.Fatalf("expected primary fallback on probe error, got %+v err=%v", got, err)
	}

	// 4. Recovery resumes routing reads to replica.
	failProbe.Store(false)
	got, err = gs.GetNode(ctx, "prod", nodeID)
	if err != nil || got == nil || got.Properties["text"] != "replica-cached" {
		t.Fatalf("expected replica recovery when lag=100ms, got %+v err=%v", got, err)
	}

	stats := monitor.Stats()
	if stats.ReplicaReads != 2 || stats.FallbackReads != 2 || stats.ProbeErrors != 1 || !stats.Healthy {
		t.Fatalf("unexpected monitor stats: %+v", stats)
	}
}

func TestLagAwareReadReplicaVectorIndex(t *testing.T) {
	ctx := context.Background()
	primary := memstore.NewVectorIndex()
	replica := memstore.NewVectorIndex()

	pID := uuid.New()
	rID := uuid.New()
	now := time.Now().UTC().Add(-time.Minute)
	primary.RegisterNode(core.Node{ID: pID, Namespace: "ns", Properties: map[string]any{"text": "primary"}, ValidFrom: now, TxTime: now})
	replica.RegisterNode(core.Node{ID: rID, Namespace: "ns", Properties: map[string]any{"text": "replica"}, ValidFrom: now, TxTime: now})
	if err := primary.Index(ctx, core.VectorEntry{ID: uuid.New(), Namespace: "ns", NodeID: &pID, Vector: []float32{1, 0}}); err != nil {
		t.Fatal(err)
	}
	if err := replica.Index(ctx, core.VectorEntry{ID: uuid.New(), Namespace: "ns", NodeID: &rID, Vector: []float32{1, 0}}); err != nil {
		t.Fatal(err)
	}

	var lag atomic.Int64
	lag.Store(int64(10 * time.Second))
	monitor := store.NewReplicaLagMonitor(func(context.Context) (time.Duration, error) {
		return time.Duration(lag.Load()), nil
	}, store.ReplicaLagConfig{
		MaxLag:        1 * time.Second,
		ProbeInterval: time.Nanosecond,
	})

	vecs := store.NewLagAwareReadReplicaVectorIndex(primary, replica, monitor)
	hits, err := vecs.Search(ctx, store.VectorQuery{Namespace: "ns", Vector: []float32{1, 0}, TopK: 1})
	if err != nil || len(hits) != 1 || hits[0].Node.ID != pID {
		t.Fatalf("expected primary vector fallback on high lag, got %+v err=%v", hits, err)
	}

	lag.Store(int64(50 * time.Millisecond))
	hits, err = vecs.Search(ctx, store.VectorQuery{Namespace: "ns", Vector: []float32{1, 0}, TopK: 1})
	if err != nil || len(hits) != 1 || hits[0].Node.ID != rID {
		t.Fatalf("expected replica vector search after recovery, got %+v err=%v", hits, err)
	}
}
