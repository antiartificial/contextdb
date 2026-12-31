package compact

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	memstore "github.com/antiartificial/contextdb/internal/store/memory"
)

func TestSleepConsolidateDistillsEpisodesAndArchivesOriginals(t *testing.T) {
	ctx := context.Background()
	graph := memstore.NewGraphStore()
	vecs := memstore.NewVectorIndex()
	evlog := memstore.NewEventLog()

	old := time.Now().UTC().Add(-48 * time.Hour)
	ep1 := core.Node{
		ID: uuid.New(), Namespace: "agent", Labels: []string{"Episode"},
		Properties: map[string]any{"text": "User prefers concise deployment checklists", "mem_type": string(core.MemoryEpisodic)},
		Vector: []float32{1, 0, 0, 0}, ValidFrom: old, TxTime: old, Confidence: 0.8,
	}
	ep2 := core.Node{
		ID: uuid.New(), Namespace: "agent", Labels: []string{"Episode"},
		Properties: map[string]any{"text": "User confirmed concise deployment checklists save review time", "mem_type": string(core.MemoryEpisodic)},
		Vector: []float32{0.98, 0.2, 0, 0}, ValidFrom: old.Add(time.Hour), TxTime: old.Add(time.Hour), Confidence: 0.85,
	}
	_ = graph.UpsertNode(ctx, ep1)
	_ = graph.UpsertNode(ctx, ep2)

	rep, err := SleepConsolidate(ctx, graph, vecs, evlog, SleepConsolidateRequest{
		Namespace:        "agent",
		AgeThreshold:     24 * time.Hour,
		MinClusterSize:   2,
		ArchiveOriginals: true,
	})
	if err != nil {
		t.Fatalf("sleep consolidate: %v", err)
	}
	if rep.ClustersCreated != 1 || rep.EpisodesArchived != 2 {
		t.Fatalf("expected 1 cluster and 2 archived episodes, got %+v", rep)
	}

	edges, err := graph.GetEdges(ctx, "agent", rep.Clusters[0].SemanticNodeID)
	if err != nil || len(edges) != 2 {
		t.Fatalf("expected 2 derived_from edges, got err=%v len=%d", err, len(edges))
	}
	for _, e := range edges {
		if e.Type != core.EdgeDerivedFrom {
			t.Fatalf("expected derived_from edge, got %s", e.Type)
		}
	}
	active, _ := graph.ValidAt(ctx, "agent", time.Now().UTC(), nil)
	if len(active) != 1 || active[0].ID != rep.Clusters[0].SemanticNodeID {
		t.Fatalf("expected only semantic node active after archival, got %d nodes", len(active))
	}
}
