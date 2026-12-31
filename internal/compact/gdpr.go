package compact

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store"
)

// ErasureRequest describes a GDPR right-to-erasure request.
type ErasureRequest struct {
	Namespace   string
	SourceID    string    // external source ID to erase (e.g. "user:123")
	EntityName  string    // optional canonical entity or alias name to erase across all registered aliases
	Reason      string    // audit reason
	EffectiveAt time.Time // when the erasure takes effect (zero = now)
}

// ErasureReport is the audit trail for a GDPR erasure.
type ErasureReport struct {
	RequestedAt      time.Time
	CompletedAt      time.Time
	Namespace        string
	SourceID         string
	NodesRetracted   int
	VectorsDeleted   int
	EdgesInvalidated int
	EventsRedacted   int
	NodeIDs          []uuid.UUID
	Errors           []string
}

// GDPRProcessor orchestrates data erasure across all storage layers.
type GDPRProcessor struct {
	graph store.GraphStore
	vecs  store.VectorIndex
	kv    store.KVStore
	log   store.EventLog
}

// NewGDPRProcessor creates a GDPR processor.
func NewGDPRProcessor(graph store.GraphStore, vecs store.VectorIndex, kv store.KVStore, log store.EventLog) *GDPRProcessor {
	return &GDPRProcessor{graph: graph, vecs: vecs, kv: kv, log: log}
}

// ProcessErasure executes a GDPR erasure request across all storage layers.
// This is NOT deletion — it's retraction with audit trail. The graph structure
// (edges, version history) is preserved with retraction markers. Vector embeddings
// and KV cache entries are fully deleted.
func (p *GDPRProcessor) ProcessErasure(ctx context.Context, req ErasureRequest) (*ErasureReport, error) {
	if req.EffectiveAt.IsZero() {
		req.EffectiveAt = time.Now()
	}

	report := &ErasureReport{
		RequestedAt: time.Now(),
		Namespace:   req.Namespace,
		SourceID:    req.SourceID,
	}

	// Step 1: Find all nodes (including expired/future versions) from this source.
	type nodeIterator interface {
		AllNodes(ctx context.Context, ns string) ([]core.Node, error)
	}
	var nodes []core.Node
	var err error
	if ni, ok := p.graph.(nodeIterator); ok {
		nodes, err = ni.AllNodes(ctx, req.Namespace)
	} else {
		nodes, err = p.graph.ValidAt(ctx, req.Namespace, req.EffectiveAt, nil)
	}
	if err != nil {
		return report, fmt.Errorf("gdpr: find nodes: %w", err)
	}

	var entityTerms []string
	if req.EntityName != "" {
		var aliasStore core.EntityAliasStore
		if p.kv != nil {
			if raw, err := p.kv.Get(ctx, core.EntityAliasKVKey(req.Namespace)); err == nil && len(raw) > 0 {
				_ = json.Unmarshal(raw, &aliasStore)
			}
		}
		entityTerms = aliasStore.ExpandEntity(req.EntityName)
	}

	var targetNodes []core.Node
	for _, n := range nodes {
		matched := false
		if req.SourceID != "" {
			if sid, ok := n.Properties["source_id"].(string); ok && sid == req.SourceID {
				matched = true
			}
		}
		if !matched && len(entityTerms) > 0 {
			text := core.NodeText(n)
			for _, term := range entityTerms {
				if core.ContainsWholeTerm(text, term) {
					matched = true
					break
				}
			}
		}
		if matched {
			targetNodes = append(targetNodes, n)
		}
	}

	// Step 2: Scrub PII and retract all target nodes.
	reason := fmt.Sprintf("GDPR erasure request: %s", req.Reason)
	for _, node := range targetNodes {
		scrubbed := node
		scrubbed.Properties = map[string]any{
			"erased":    true,
			"erased_at": req.EffectiveAt.UTC().Format(time.RFC3339),
		}
		scrubbed.Vector = nil
		scrubbed.Fingerprint = ""
		scrubbed.TxTime = req.EffectiveAt
		if err := p.graph.UpsertNode(ctx, scrubbed); err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("scrub %s: %v", node.ID, err))
		}
		if err := p.graph.RetractNode(ctx, req.Namespace, node.ID, reason, req.EffectiveAt); err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("retract %s: %v", node.ID, err))
			continue
		}
		report.NodesRetracted++
		report.NodeIDs = append(report.NodeIDs, node.ID)
	}

	// Step 3: Delete vector embeddings by NodeID (not random VectorEntry.ID).
	if p.vecs != nil {
		type nodeVectorDeleter interface {
			DeleteByNodeID(ctx context.Context, ns string, nodeID uuid.UUID) (int, error)
		}
		for _, node := range targetNodes {
			if deleter, ok := p.vecs.(nodeVectorDeleter); ok {
				deleted, err := deleter.DeleteByNodeID(ctx, req.Namespace, node.ID)
				if err != nil {
					report.Errors = append(report.Errors, fmt.Sprintf("delete vector %s: %v", node.ID, err))
					continue
				}
				report.VectorsDeleted += deleted
				continue
			}
			if err := p.vecs.Delete(ctx, req.Namespace, node.ID); err != nil {
				report.Errors = append(report.Errors, fmt.Sprintf("delete vector %s: %v", node.ID, err))
				continue
			}
			report.VectorsDeleted++
		}
	}

	// Step 4: Invalidate edges from/to target nodes.
	// Skip "retracted" self-edges that RetractNode itself created — those are
	// internal audit markers and are not subject to separate invalidation.
	for _, node := range targetNodes {
		nodeID := node.ID
		edges, err := p.graph.GetEdges(ctx, req.Namespace, nodeID)
		if err != nil {
			continue
		}
		for _, e := range edges {
			if e.Type == core.EdgeRetracted && e.Src == e.Dst {
				continue // skip the self-retraction marker
			}
			if err := p.graph.InvalidateEdge(ctx, req.Namespace, e.ID, req.EffectiveAt); err != nil {
				continue
			}
			report.EdgesInvalidated++
		}
		// Also invalidate incoming edges.
		edgesTo, err := p.graph.GetEdgesTo(ctx, req.Namespace, nodeID)
		if err != nil {
			continue
		}
		for _, e := range edgesTo {
			if e.Type == core.EdgeRetracted && e.Src == e.Dst {
				continue // skip the self-retraction marker
			}
			if err := p.graph.InvalidateEdge(ctx, req.Namespace, e.ID, req.EffectiveAt); err != nil {
				continue
			}
			report.EdgesInvalidated++
		}
	}

	// Step 5: Evict KV cache entries for this source (best-effort).
	if p.kv != nil {
		cacheKey := fmt.Sprintf("%s:source:%s", req.Namespace, req.SourceID)
		_ = p.kv.Delete(ctx, cacheKey)
	}

	report.CompletedAt = time.Now()
	return report, nil
}
