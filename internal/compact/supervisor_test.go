package compact

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/antiartificial/contextdb/internal/observe"
	"github.com/antiartificial/contextdb/internal/store"
	memstore "github.com/antiartificial/contextdb/internal/store/memory"
)

type leasedGraphStore struct {
	*memstore.GraphStore
	mu     sync.Mutex
	locked map[string]bool
}

func (l *leasedGraphStore) AcquireReviewLease(_ context.Context, key string) (func() error, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.locked[key] {
		return nil, store.ErrReviewLeaseBusy
	}
	l.locked[key] = true
	return func() error {
		l.mu.Lock()
		delete(l.locked, key)
		l.mu.Unlock()
		return nil
	}, nil
}

func TestSupervisorLeaseCoordinationAndMetrics(t *testing.T) {
	graph := &leasedGraphStore{
		GraphStore: memstore.NewGraphStore(),
		locked:     make(map[string]bool),
	}
	vecs := memstore.NewVectorIndex()
	evlog := memstore.NewEventLog()
	reg := observe.NewRegistry()

	sup := NewSupervisor(graph, vecs, evlog, SupervisorConfig{
		Namespaces:            []string{"ops"},
		ConsolidationInterval: 20 * time.Millisecond,
		RecallInterval:        20 * time.Millisecond,
		CompactionInterval:    20 * time.Millisecond,
		Registry:              reg,
	}, nil)

	// Hold consolidation lease from a simulated peer replica; supervisor must
	// skip consolidation cleanly while still running recall and compaction.
	release, err := graph.AcquireReviewLease(context.Background(), "worker:consolidation:ops")
	if err != nil {
		t.Fatalf("AcquireReviewLease: %v", err)
	}
	sup.RunOnce(context.Background())
	if err := release(); err != nil {
		t.Fatalf("release lease: %v", err)
	}

	if got := sup.leaseSkippedTotal.Value(); got != 1 {
		t.Fatalf("leaseSkippedTotal = %d, want 1", got)
	}
	if got := sup.cyclesTotal.Value(); got != 2 {
		t.Fatalf("cyclesTotal = %d, want 2 (recall + compaction)", got)
	}

	// Start/Stop lifecycle under -race must exit cleanly without leaking goroutines.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sup.Start(ctx)
	time.Sleep(45 * time.Millisecond)
	sup.Stop()

	if got := sup.cyclesTotal.Value(); got < 3 {
		t.Fatalf("expected scheduled cycles to advance counter, got %d", got)
	}
	if got := sup.errorsTotal.Value(); got != 0 {
		t.Fatalf("errorsTotal = %d, want 0", got)
	}
}
