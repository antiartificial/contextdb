package client

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/ingest"
	"github.com/antiartificial/contextdb/internal/store"
	"github.com/google/uuid"
)

// WriteRequest describes a single write operation.
type WriteRequest struct {
	// NodeID optionally supplies a stable graph identity. It is useful when a
	// caller persists its own approval decision and may retry this write.
	NodeID uuid.UUID

	// IdempotencyKey identifies one logical write across retries. When set, it
	// also makes the recovery operation ID stable within this namespace.
	IdempotencyKey string

	// Content is the raw text of the claim, memory, or fact.
	Content string

	// SourceID is the external identifier of the asserting source.
	// Used to look up or create a Source record and apply its credibility.
	SourceID string

	// Labels are caller-defined node labels (e.g. "Claim", "Skill", "Episode").
	Labels []string

	// Properties are arbitrary key-value metadata stored on the node.
	Properties map[string]any

	// Vector is the pre-computed embedding. If nil, the node is stored
	// without a vector and will not appear in ANN search results.
	Vector []float32

	// ModelID identifies the embedding model that produced Vector.
	ModelID string

	// Confidence is the initial confidence score [0,1].
	// If 0, defaults to the source's effective credibility.
	Confidence float64

	// ValidFrom is when the fact became true in the world.
	// Defaults to time.Now() if zero.
	ValidFrom time.Time

	// ValidUntil is an optional expiration timestamp for time-bounded facts.
	ValidUntil *time.Time

	// MemType sets the memory type for decay rate selection.
	// Only meaningful for agent-memory namespaces.
	MemType core.MemoryType

	// EpistemicType optionally records the claim epistemic classification
	// (e.g. "fact", "inference", "opinion", "observation").
	EpistemicType string

	// DependsOn lists node IDs that must be written before this request.
	// Used by WriteBatchOrdered to determine write order. Each UUID should
	// match a "node_id" property on another request in the same batch.
	// Dependencies on IDs outside the batch are silently ignored.
	DependsOn []uuid.UUID

	// SkipDedup bypasses content fingerprint deduplication. Use this when
	// intentionally re-ingesting the same text as a distinct claim.
	SkipDedup bool

	// Dedup opts this write into content fingerprint deduplication even when
	// Options.DedupWrites is false.
	Dedup bool

	// Provenance binds this claim to the originating agent, session, tool call,
	// prompt digest, and source URL for end-to-end auditability.
	Provenance *core.Provenance
}

// WriteResult describes the outcome of a write operation.
type WriteResult struct {
	// NodeID is the ID of the written node, or the existing node ID if
	// the write was rejected as a near-duplicate.
	NodeID uuid.UUID

	// Admitted indicates whether the node was written to the graph.
	// False means the admission gate rejected it (see Reason).
	Admitted bool

	// Reason explains a rejection.
	Reason string

	// ConflictIDs are IDs of nodes this write contradicts.
	ConflictIDs []uuid.UUID
}

// RecoverPendingWrites reconciles durable write intents that were interrupted
// between stores. It is safe to call after restarting a process. A returned
// error means at least one intent remains pending and must not be reported as
// a successful write.
func (h *NamespaceHandle) RecoverPendingWrites(ctx context.Context) error {
	if err := ingest.Recover(ctx, h.db.graph, h.db.vecs, h.db.log, h.cfg.ID); err != nil {
		return fmt.Errorf("recover pending writes: %w", err)
	}
	if err := ingest.RecoverFeedback(ctx, h.db.graph, h.db.log, h.cfg.ID); err != nil {
		return fmt.Errorf("recover pending feedback: %w", err)
	}
	return nil
}

// Write ingests a new claim, memory, or fact into the namespace.
// It runs through the admission gate (credibility floor, near-duplicate
// check, novelty threshold) before writing.
func (h *NamespaceHandle) Write(ctx context.Context, req WriteRequest) (WriteResult, error) {
	start := time.Now()
	h.db.metrics.IngestTotal.Inc()
	if key := strings.TrimSpace(req.IdempotencyKey); key != "" {
		unlock := h.lockIdempotency(key)
		defer unlock()
		release, err := h.acquireCoordinationLease(ctx, "write", key)
		if err != nil {
			return WriteResult{}, fmt.Errorf("write: %w", err)
		}
		defer release()
	}

	// Enforce declarative namespace governance policy at the write boundary.
	pol, polErr := h.GovernancePolicy(ctx)
	if polErr != nil {
		return WriteResult{}, fmt.Errorf("write: load governance policy: %w", polErr)
	}
	if pol != nil && !pol.IsEmpty() {
		if err := pol.ValidateSource(req.SourceID); err != nil {
			h.db.metrics.IngestRejected.Inc()
			return WriteResult{Admitted: false, Reason: err.Error()}, nil
		}
		if pol.RedactPII {
			if req.Content != "" {
				req.Content, _ = core.RedactPIIString(req.Content)
			}
			if len(req.Properties) > 0 {
				cloned := make(map[string]any, len(req.Properties))
				for k, v := range req.Properties {
					cloned[k] = v
				}
				core.RedactProperties(cloned)
				req.Properties = cloned
			}
		}
	}
	fingerprint := ""
	if (h.db.opts.DedupWrites || req.Dedup) && !req.SkipDedup && req.Content != "" {
		fingerprint = core.ContentFingerprint(req.Content)
		if fingerprint != "" {
			existing, err := h.db.graph.GetNodeByFingerprint(ctx, h.cfg.ID, fingerprint)
			if err != nil {
				return WriteResult{}, fmt.Errorf("write: fingerprint lookup: %w", err)
			}
			if existing != nil {
				if req.SourceID != "" && req.SourceID != existing.Properties["source_id"] {
					admitted, err := h.recordCorroboration(ctx, existing, req)
					if err != nil {
						return WriteResult{}, fmt.Errorf("write: record corroboration: %w", err)
					}
					if !admitted {
						h.db.metrics.IngestRejected.Inc()
						return WriteResult{Admitted: false, Reason: "source credibility below floor (< 0.05)"}, nil
					}
				} else if err := h.db.graph.TouchNode(ctx, h.cfg.ID, existing.ID, time.Now()); err != nil {
					return WriteResult{}, fmt.Errorf("write: touch deduplicated node: %w", err)
				}
				h.db.metrics.AdmissionDuplicateSkipped.Inc()
				h.db.metrics.IngestAdmitted.Inc()
				h.db.metrics.IngestLatency.ObserveDuration(time.Since(start))
				h.db.logger.Debug("write deduplicated",
					"namespace", h.cfg.ID,
					"node_id", existing.ID,
					"source", req.SourceID)
				return WriteResult{
					NodeID:   existing.ID,
					Admitted: true,
					Reason:   "deduplicated",
				}, nil
			}
		}
	}

	// Auto-embed if no vector provided and embedder is configured
	if len(req.Vector) == 0 && req.Content != "" && h.db.opts.Embedder != nil {
		vecs, err := h.db.opts.Embedder.Embed(ctx, []string{req.Content})
		if err != nil {
			return WriteResult{}, fmt.Errorf("write: auto-embed: %w", err)
		}
		if len(vecs) > 0 {
			req.Vector = vecs[0]
			if req.ModelID == "" {
				req.ModelID = h.db.opts.EmbedModel
			}
		}
	}

	// Resolve or create source
	src, err := h.resolveSource(ctx, req.SourceID)
	if err != nil {
		return WriteResult{}, fmt.Errorf("write: resolve source: %w", err)
	}

	// Set ValidFrom and optional governance default TTL.
	validFrom := req.ValidFrom
	if validFrom.IsZero() {
		validFrom = time.Now()
	}
	if req.ValidUntil == nil && pol != nil && pol.DefaultTTLSeconds > 0 {
		exp := validFrom.Add(time.Duration(pol.DefaultTTLSeconds) * time.Second)
		req.ValidUntil = &exp
	}

	// Set confidence. Default writes inherit the source's effective credibility
	// directly rather than squaring it with decision.ConfidenceMultiplier.
	explicitConfidence := req.Confidence > 0
	confidence := req.Confidence
	if !explicitConfidence {
		confidence = src.EffectiveCredibility()
	}

	// Build candidate node
	props := make(map[string]any, len(req.Properties)+4)
	for k, v := range req.Properties {
		props[k] = v
	}
	if req.Content != "" {
		props["text"] = req.Content
	}
	if req.SourceID != "" {
		props["source_id"] = req.SourceID
	}
	if req.MemType != "" {
		props["mem_type"] = string(req.MemType)
	}
	if req.EpistemicType != "" {
		props["epistemic_type"] = req.EpistemicType
	}
	props = core.ApplyProvenance(props, req.Provenance)
	if matchedEntities := h.matchCanonicalEntities(ctx, req.Content+" "+req.SourceID); len(matchedEntities) > 0 {
		props["canonical_entities"] = matchedEntities
	}

	nodeID := req.NodeID
	if nodeID == uuid.Nil {
		if req.IdempotencyKey != "" {
			nodeID = uuid.NewSHA1(uuid.NameSpaceURL, []byte("contextdb/node/"+h.cfg.ID+"/"+req.IdempotencyKey))
		} else {
			nodeID = uuid.New()
		}
	}
	candidate := core.Node{
		ID:          nodeID,
		Namespace:   h.cfg.ID,
		Labels:      req.Labels,
		Properties:  props,
		Vector:      req.Vector,
		ModelID:     req.ModelID,
		Fingerprint: fingerprint,
		Confidence:  confidence,
		ValidFrom:   validFrom,
		ValidUntil:  req.ValidUntil,
		TxTime:      time.Now(),
	}

	// Quick ANN scan for near-duplicate detection, hydrated against live graph
	// state so retracted or expired nodes never trigger false duplicate blocks.
	var nearest []core.ScoredNode
	if len(req.Vector) > 0 && !req.SkipDedup {
		now := time.Now()
		rawNearest, err := h.db.vecs.Search(ctx, store.VectorQuery{
			Namespace: h.cfg.ID,
			Vector:    req.Vector,
			TopK:      5,
			AsOf:      now,
		})
		if err != nil {
			return WriteResult{}, fmt.Errorf("write: near-duplicate scan: %w", err)
		}
		for _, item := range rawNearest {
			if item.Node.ID == uuid.Nil {
				nearest = append(nearest, item)
				continue
			}
			current, err := h.db.graph.GetNode(ctx, h.cfg.ID, item.Node.ID)
			if err != nil {
				return WriteResult{}, fmt.Errorf("write: hydrate near-duplicate candidate: %w", err)
			}
			if current == nil || !current.IsValidAt(now) {
				continue
			}
			item.Node = *current
			nearest = append(nearest, item)
		}
	}

	// Admission gate
	decision := ingest.Admit(ingest.AdmitRequest{
		Candidate:         candidate,
		Source:            src,
		NearestNeighbours: nearest,
		Threshold:         h.cfg.AdmitThreshold,
	})

	if !decision.Admit {
		h.db.metrics.IngestRejected.Inc()
		switch {
		case containsStr(decision.Reason, "credibility below floor"):
			h.db.metrics.AdmissionTrollRejected.Inc()
		case containsStr(decision.Reason, "near-duplicate"):
			h.db.metrics.AdmissionDuplicateSkipped.Inc()
		default:
			h.db.metrics.AdmissionThresholdFailed.Inc()
		}
		h.db.logger.Debug("write rejected",
			"namespace", h.cfg.ID,
			"source", req.SourceID,
			"reason", decision.Reason)
		return WriteResult{Admitted: false, Reason: decision.Reason}, nil
	}

	// Apply confidence multiplier only to caller-supplied confidence; default
	// writes already start at src.EffectiveCredibility().
	if explicitConfidence {
		candidate.Confidence = confidence * decision.ConfidenceMultiplier
	} else {
		candidate.Confidence = confidence
	}

	// Persist a durable intent before changing either store. The fixed vector
	// entry ID makes replay idempotent for indexes that replace by entry ID.
	var vectorEntry *core.VectorEntry
	if len(req.Vector) > 0 {
		nID := candidate.ID
		vectorEntry = &core.VectorEntry{
			ID:        uuid.New(),
			Namespace: h.cfg.ID,
			NodeID:    &nID,
			Vector:    req.Vector,
			Text:      req.Content,
			ModelID:   req.ModelID,
			CreatedAt: time.Now(),
		}
	}

	// The helper is recoverable rather than atomic. A returned error may mean
	// the graph has the node while the vector is still pending reconciliation.
	t0 := time.Now()
	operationID := uuid.New()
	if req.IdempotencyKey != "" {
		operationID = uuid.NewSHA1(uuid.NameSpaceURL, []byte("contextdb/write/"+h.cfg.ID+"/"+req.IdempotencyKey))
	}
	plan := ingest.WritePlan{
		ID:          operationID,
		RequestHash: writeRequestHash(req, nodeID),
		Node:        &candidate,
		Vector:      vectorEntry,
	}
	var persistErr error
	if req.IdempotencyKey == "" {
		persistErr = ingest.PersistNew(ctx, h.db.graph, h.db.vecs, h.db.log, plan)
	} else {
		persistErr = ingest.Persist(ctx, h.db.graph, h.db.vecs, h.db.log, plan)
	}
	if persistErr != nil {
		return WriteResult{}, fmt.Errorf("write: persist recoverable write: %w", persistErr)
	}
	h.db.metrics.GraphUpsertLatency.ObserveDuration(time.Since(t0))
	h.db.metrics.GraphUpsertTotal.Inc()
	h.db.metrics.NodeCount.Add(1)

	if vectorEntry != nil {
		h.db.metrics.VectorIndexLatency.ObserveDuration(time.Since(t0))
		h.db.metrics.VectorIndexTotal.Inc()
	}

	h.db.metrics.IngestAdmitted.Inc()
	h.db.metrics.IngestLatency.ObserveDuration(time.Since(start))

	// Conflict detection (if we have nearest neighbours to check against)
	var conflictIDs []uuid.UUID
	if len(nearest) > 0 {
		detector := ingest.NewConflictDetector(h.db.graph, h.db.opts.LLMProvider).
			WithClassifier(h.db.opts.ContradictionClassifier)
		cResult, cErr := detector.Detect(ctx, candidate, nearest)
		if cErr != nil {
			h.db.logger.Warn("conflict detection failed", "error", cErr)
		} else {
			conflictIDs = cResult.ConflictIDs
		}
	}

	h.db.logger.Debug("write admitted",
		"namespace", h.cfg.ID,
		"node_id", candidate.ID,
		"source", req.SourceID,
		"confidence", candidate.Confidence,
		"conflicts", len(conflictIDs))

	return WriteResult{
		NodeID:      candidate.ID,
		Admitted:    true,
		ConflictIDs: conflictIDs,
	}, nil
}

// recordCorroboration keeps independent assertions inspectable without storing
// another copy of the text or paying for a second embedding. The graph store
// versions this node, so earlier transaction-time views retain the old evidence.
func (h *NamespaceHandle) recordCorroboration(ctx context.Context, existing *core.Node, req WriteRequest) (bool, error) {
	src, err := h.resolveSource(ctx, req.SourceID)
	if err != nil {
		return false, err
	}
	if src.EffectiveCredibility() <= 0.05 {
		return false, nil
	}
	conditional, ok := h.db.graph.(store.ConditionalNodeStore)
	if !ok {
		return false, fmt.Errorf("backend does not support conditional node updates")
	}
	occurrenceID := ""
	if req.IdempotencyKey != "" {
		occurrenceID = uuid.NewSHA1(uuid.NameSpaceURL, []byte("contextdb/corroboration/"+h.cfg.ID+"/"+req.SourceID+"/"+req.IdempotencyKey)).String()
	}
	validFrom := req.ValidFrom
	if validFrom.IsZero() {
		validFrom = time.Now()
	}
	confidence := req.Confidence
	if confidence == 0 {
		confidence = src.EffectiveCredibility()
	}
	for attempt := 0; attempt < 16; attempt++ {
		if existing.ValidUntil != nil && !time.Now().Before(*existing.ValidUntil) {
			return false, fmt.Errorf("canonical node %s was retracted; retry write", existing.ID)
		}
		props := make(map[string]any, len(existing.Properties)+1)
		for key, value := range existing.Properties {
			props[key] = value
		}
		var evidence []any
		switch stored := props["corroborating_sources"].(type) {
		case []any:
			evidence = append(evidence, stored...)
		case []map[string]any:
			for _, item := range stored {
				evidence = append(evidence, item)
			}
		}
		for _, item := range evidence {
			if record, ok := item.(map[string]any); ok && occurrenceID != "" && record["occurrence_id"] == occurrenceID {
				return true, nil
			}
		}
		evidence = append(evidence, map[string]any{
			"source_id":     req.SourceID,
			"valid_from":    validFrom.UTC().Format(time.RFC3339Nano),
			"observed_at":   time.Now().UTC().Format(time.RFC3339Nano),
			"confidence":    confidence,
			"occurrence_id": occurrenceID,
		})
		props["corroborating_sources"] = evidence
		updated := *existing
		updated.Properties = props
		updated.TxTime = time.Now()
		written, err := conditional.UpsertNodeIfVersion(ctx, updated, existing.Version)
		if err != nil {
			return false, err
		}
		if written {
			return true, nil
		}
		existing, err = h.db.graph.GetNode(ctx, h.cfg.ID, existing.ID)
		if err != nil {
			return false, err
		}
		if existing == nil {
			return false, fmt.Errorf("canonical node disappeared during corroboration")
		}
	}
	return false, fmt.Errorf("canonical node %s changed repeatedly; retry write", existing.ID)
}

// RetractSourceAssertion removes one source's support for a canonical claim.
// The graph records a new node version, preserving earlier KnownAt views.
// Independent corroboration keeps the claim active; the last assertion
// retracts the node at effectiveAt.
func (h *NamespaceHandle) RetractSourceAssertion(ctx context.Context, nodeID uuid.UUID, sourceID, reason string, effectiveAt time.Time) error {
	if sourceID == "" {
		return fmt.Errorf("retract source assertion: source ID required")
	}
	if effectiveAt.IsZero() {
		effectiveAt = time.Now()
	}
	conditional, ok := h.db.graph.(store.ConditionalNodeStore)
	if !ok {
		return fmt.Errorf("retract source assertion: backend does not support conditional node updates")
	}
	for attempt := 0; attempt < 16; attempt++ {
		node, err := h.db.graph.GetNode(ctx, h.cfg.ID, nodeID)
		if err != nil {
			return err
		}
		if node == nil {
			return fmt.Errorf("retract source assertion: node %s not found", nodeID)
		}
		if node.ValidUntil != nil && !effectiveAt.Before(*node.ValidUntil) {
			return fmt.Errorf("retract source assertion: node %s is already retracted", nodeID)
		}
		props := make(map[string]any, len(node.Properties))
		for key, value := range node.Properties {
			props[key] = value
		}
		primary, _ := props["source_id"].(string)
		removed := primary == sourceID
		var remaining []any
		if records, ok := props["corroborating_sources"].([]any); ok {
			for _, item := range records {
				record, ok := item.(map[string]any)
				if !ok {
					continue
				}
				if record["source_id"] == sourceID {
					removed = true
					continue
				}
				remaining = append(remaining, item)
			}
		}
		if !removed {
			return fmt.Errorf("retract source assertion: source %q does not support node %s", sourceID, nodeID)
		}
		lastAssertion := primary == sourceID && len(remaining) == 0
		if primary == sourceID && !lastAssertion {
			first := remaining[0].(map[string]any)
			props["source_id"] = first["source_id"]
			if confidence, ok := first["confidence"].(float64); ok {
				node.Confidence = confidence
			}
			remaining = remaining[1:]
		}
		props["corroborating_sources"] = remaining
		props["last_source_retraction"] = map[string]any{"source_id": sourceID, "reason": reason, "at": effectiveAt.UTC().Format(time.RFC3339Nano)}
		node.Properties = props
		node.TxTime = effectiveAt
		if lastAssertion {
			node.ValidUntil = &effectiveAt
			atomic, ok := h.db.graph.(store.AtomicNodeEdgeStore)
			if !ok {
				return fmt.Errorf("retract source assertion: backend does not support atomic audit updates")
			}
			updated, err := atomic.UpsertNodeAndEdgeIfVersion(ctx, *node, node.Version, core.Edge{
				ID: uuid.New(), Namespace: h.cfg.ID, Src: nodeID, Dst: nodeID,
				Type: core.EdgeRetracted, Weight: 1,
				Properties: map[string]any{"reason": reason}, ValidFrom: effectiveAt, TxTime: effectiveAt,
			})
			if err != nil {
				return err
			}
			if !updated {
				continue
			}
			return nil
		}
		updated, err := conditional.UpsertNodeIfVersion(ctx, *node, node.Version)
		if err != nil {
			return err
		}
		if !updated {
			continue
		}
		return nil
	}
	return fmt.Errorf("retract source assertion: node %s changed repeatedly; retry", nodeID)
}

// IngestText runs raw text through the extraction pipeline, producing nodes
// and edges automatically. Requires Options.Extractor to be set.
func (h *NamespaceHandle) IngestText(ctx context.Context, text, sourceID string) (*ingest.IngestResult, error) {
	if h.db.opts.Extractor == nil {
		return nil, fmt.Errorf("IngestText: no extractor configured")
	}

	pipeline := ingest.NewPipeline(
		h.db.opts.Extractor,
		h.db.graph,
		h.db.vecs,
		h.db.log,
		ingest.PipelineConfig{AdmitThreshold: h.cfg.AdmitThreshold},
	)

	return pipeline.Ingest(ctx, ingest.IngestRequest{
		Text:      text,
		Namespace: h.cfg.ID,
		SourceID:  sourceID,
	})
}

// WriteBatch writes multiple items in a single call. Returns results
// in the same order as requests. Partial failures are possible — if one
// write fails the remaining writes still execute. The first error
// encountered (if any) is returned alongside the partial results.
func (h *NamespaceHandle) WriteBatch(ctx context.Context, reqs []WriteRequest) ([]WriteResult, error) {
	results := make([]WriteResult, len(reqs))
	var firstErr error
	for i, req := range reqs {
		res, err := h.Write(ctx, req)
		if err != nil {
			results[i] = WriteResult{Reason: err.Error()}
			if firstErr == nil {
				firstErr = fmt.Errorf("WriteBatch[%d]: %w", i, err)
			}
			continue
		}
		results[i] = res
	}
	return results, firstErr
}

// WriteBatchOrdered writes nodes in dependency order. Requests are
// topologically sorted by DependsOn before writing. If there is a
// cycle, an error is returned. Requests without dependencies are
// written first. Results are indexed to match the original request
// slice, not the execution order.
func (h *NamespaceHandle) WriteBatchOrdered(ctx context.Context, reqs []WriteRequest) ([]WriteResult, error) {
	if len(reqs) <= 1 {
		return h.WriteBatch(ctx, reqs)
	}

	ordered, err := topoSort(reqs)
	if err != nil {
		return nil, err
	}

	results := make([]WriteResult, len(reqs))
	for _, idx := range ordered {
		res, err := h.Write(ctx, reqs[idx])
		results[idx] = res
		if err != nil {
			return results, fmt.Errorf("write %d: %w", idx, err)
		}
	}
	return results, nil
}
