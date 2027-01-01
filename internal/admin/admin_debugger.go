package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/observe"
	"github.com/antiartificial/contextdb/internal/store"
	"github.com/antiartificial/contextdb/pkg/client"
)

func (h *adminHandler) handleExplainRank(w http.ResponseWriter, r *http.Request) {
	var req adminExplainRankRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ns := strings.TrimSpace(req.Namespace)
	if ns == "" {
		http.Error(w, "missing namespace", http.StatusBadRequest)
		return
	}
	ns = h.scopedNamespace(r.Context(), ns)
	nodeID, err := uuid.Parse(strings.TrimSpace(req.NodeID))
	if err != nil {
		http.Error(w, "invalid node_id", http.StatusBadRequest)
		return
	}
	otherNodeID, err := uuid.Parse(strings.TrimSpace(req.OtherNodeID))
	if err != nil {
		http.Error(w, "invalid other_node_id", http.StatusBadRequest)
		return
	}
	explanation, err := h.db.Namespace(ns, "").ExplainRank(r.Context(), client.ExplainRankRequest{
		NodeID:      nodeID,
		OtherNodeID: otherNodeID,
		Text:        req.Text,
		Vector:      req.Vector,
		MaxDepth:    req.MaxDepth,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(explanation)
}

// handleBeliefAudit returns the evidence trail for one claim.
// Query params:
//   - ns: namespace (required)
//   - id: node UUID (required)
func (h *adminHandler) handleBeliefAudit(w http.ResponseWriter, r *http.Request) {
	ns := strings.TrimSpace(r.URL.Query().Get("ns"))
	if ns == "" {
		http.Error(w, "missing ns parameter", http.StatusBadRequest)
		return
	}
	rawID := strings.TrimSpace(r.URL.Query().Get("id"))
	if rawID == "" {
		http.Error(w, "missing id parameter", http.StatusBadRequest)
		return
	}
	nodeID, err := uuid.Parse(rawID)
	if err != nil {
		http.Error(w, "invalid id parameter", http.StatusBadRequest)
		return
	}

	graph := h.graph
	evaluationID := strings.TrimSpace(r.URL.Query().Get("evaluation_id"))
	if evaluationID != "" {
		h.evalMu.Lock()
		graph = h.evaluations[evaluationID]
		h.evalMu.Unlock()
		if graph == nil {
			http.Error(w, "ranking evaluation context not found or expired", http.StatusNotFound)
			return
		}
	} else {
		ns = h.scopedNamespace(r.Context(), ns)
	}
	audit, err := observe.AuditBelief(r.Context(), graph, ns, nodeID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if audit == nil {
		http.Error(w, "node not found", http.StatusNotFound)
		return
	}
	response, err := h.buildBeliefAuditResponse(r.Context(), ns, audit, graph, evaluationID == "")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

func (h *adminHandler) buildBeliefAuditResponse(ctx context.Context, ns string, audit *observe.BeliefAudit, graph store.GraphStore, includeSourceTimeline bool) (adminBeliefAuditResponse, error) {
	summary, err := h.buildEpistemicsSummary(ctx, ns, audit, graph, includeSourceTimeline)
	if err != nil {
		return adminBeliefAuditResponse{}, err
	}
	return adminBeliefAuditResponse{
		Node:              audit.Node,
		Source:            audit.Source,
		Supporters:        audit.Supporters,
		Contradictors:     audit.Contradictors,
		ProvenanceChain:   audit.ProvenanceChain,
		ConfidenceHistory: audit.ConfidenceHistory,
		AuditedAt:         audit.AuditedAt,
		Epistemics:        summary,
	}, nil
}

func (h *adminHandler) buildEpistemicsSummary(ctx context.Context, ns string, audit *observe.BeliefAudit, graph store.GraphStore, includeSourceTimeline bool) (adminEpistemicsSummary, error) {
	summary := adminEpistemicsSummary{
		NodeID:    audit.Node.ID.String(),
		Namespace: audit.Node.Namespace,
		Text:      core.NodeText(audit.Node),
		Labels:    audit.Node.Labels,
		Counts: adminEpistemicsCounts{
			Supporters:         len(audit.Supporters),
			Contradictors:      len(audit.Contradictors),
			Provenance:         len(audit.ProvenanceChain),
			ConfidenceVersions: len(audit.ConfidenceHistory),
		},
	}
	if audit.Source != nil {
		summary.Source = adminSourceContext{
			ID:                   audit.Source.ID.String(),
			ExternalID:           audit.Source.ExternalID,
			Labels:               audit.Source.Labels,
			EffectiveCredibility: audit.Source.EffectiveCredibility(),
			CredibilityVariance:  audit.Source.CredibilityVariance(),
			Alpha:                audit.Source.Alpha,
			Beta:                 audit.Source.Beta,
			ClaimsAsserted:       audit.Source.ClaimsAsserted,
			ClaimsValidated:      audit.Source.ClaimsValidated,
			ClaimsRefuted:        audit.Source.ClaimsRefuted,
			UpdatedAt:            formatOptionalTime(audit.Source.UpdatedAt),
		}
		if includeSourceTimeline {
			timeline, err := h.db.Namespace(ns, "").SourceTrustTimeline(ctx, audit.Source.ExternalID, time.Time{})
			if err != nil {
				return summary, err
			}
			for _, point := range timeline {
				summary.SourceTrustTimeline = append(summary.SourceTrustTimeline, adminSourceTrustPoint{Time: point.TxTime.Format(time.RFC3339), SourceID: point.SourceID, NodeID: point.NodeID.String(), Action: point.Action, SourceCredibility: point.SourceCredibility, Reason: point.Reason})
			}
		}
		summary.Counts.SourceTrustPoints = len(summary.SourceTrustTimeline)
	}
	for _, point := range audit.ConfidenceHistory {
		summary.ConfidenceTimeline = append(summary.ConfidenceTimeline, adminConfidenceTimelinePoint{
			Time:       point.Time.Format(time.RFC3339),
			Confidence: point.Confidence,
			Version:    point.Version,
		})
	}
	for _, contradictor := range audit.Contradictors {
		summary.ContradictionPaths = append(summary.ContradictionPaths, buildAdminContradictionPath(audit.Node, contradictor))
	}
	graphContext, err := buildAdminGraphContext(ctx, graph, ns, audit.Node.ID)
	if err != nil {
		return summary, err
	}
	summary.GraphContext = graphContext
	summary.Counts.GraphNeighbors = len(graphContext)
	return summary, nil
}

func buildAdminGraphContext(ctx context.Context, graph store.GraphStore, ns string, nodeID uuid.UUID) ([]adminGraphContextNode, error) {
	outgoing, err := graph.EdgesFrom(ctx, ns, nodeID, nil)
	if err != nil {
		return nil, err
	}
	incoming, err := graph.EdgesTo(ctx, ns, nodeID, nil)
	if err != nil {
		return nil, err
	}
	context := make([]adminGraphContextNode, 0, len(outgoing)+len(incoming))
	for _, edge := range outgoing {
		node, err := graph.GetNode(ctx, ns, edge.Dst)
		if err != nil {
			return nil, err
		}
		if node == nil {
			continue
		}
		context = append(context, buildAdminGraphContextNode(*node, edge, "outgoing"))
	}
	for _, edge := range incoming {
		node, err := graph.GetNode(ctx, ns, edge.Src)
		if err != nil {
			return nil, err
		}
		if node == nil {
			continue
		}
		context = append(context, buildAdminGraphContextNode(*node, edge, "incoming"))
	}
	sort.SliceStable(context, func(i, j int) bool {
		if context[i].Relation == context[j].Relation {
			return context[i].NodeID < context[j].NodeID
		}
		return context[i].Relation < context[j].Relation
	})
	return context, nil
}

func buildAdminGraphContextNode(node core.Node, edge core.Edge, direction string) adminGraphContextNode {
	return adminGraphContextNode{
		NodeID:     node.ID.String(),
		Text:       core.NodeText(node),
		SourceID:   nodeSourceID(node),
		Labels:     node.Labels,
		Relation:   adminEdgeRelation(edge.Type, direction),
		Direction:  direction,
		EdgeType:   edge.Type,
		EdgeWeight: edge.Weight,
		Confidence: node.Confidence,
		ValidFrom:  formatOptionalTime(node.ValidFrom),
	}
}

func buildAdminContradictionPath(claim core.Node, evidence observe.EvidenceNode) adminContradictionPath {
	direction := "incoming"
	if evidence.Edge.Src == claim.ID {
		direction = "outgoing"
	}
	gap := claim.Confidence - evidence.Node.Confidence
	if gap < 0 {
		gap = -gap
	}
	return adminContradictionPath{
		Direction:     direction,
		Relation:      adminEdgeRelation(evidence.Edge.Type, direction),
		ClaimID:       claim.ID.String(),
		ClaimText:     core.NodeText(claim),
		OtherNodeID:   evidence.Node.ID.String(),
		OtherText:     core.NodeText(evidence.Node),
		OtherSourceID: nodeSourceID(evidence.Node),
		EdgeID:        evidence.Edge.ID.String(),
		EdgeWeight:    evidence.Edge.Weight,
		Severity:      adminContradictionSeverity(gap, evidence.Edge.Weight),
		ConfidenceGap: gap,
	}
}

func adminEdgeRelation(edgeType, direction string) string {
	switch edgeType {
	case core.EdgeSupports:
		if direction == "incoming" {
			return "supported by"
		}
		return "supports"
	case core.EdgeContradicts:
		if direction == "incoming" {
			return "contradicted by"
		}
		return "contradicts"
	case core.EdgeDerivedFrom:
		if direction == "incoming" {
			return "derived into"
		}
		return "derived from"
	default:
		if direction == "incoming" {
			return "linked from"
		}
		return "links to"
	}
}

func adminContradictionSeverity(confidenceGap, edgeWeight float64) string {
	strength := edgeWeight
	if strength == 0 {
		strength = 1
	}
	switch {
	case confidenceGap >= 0.5 || strength >= 0.9:
		return "high"
	case confidenceGap >= 0.2 || strength >= 0.5:
		return "medium"
	default:
		return "low"
	}
}

func formatOptionalTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

type searchResult struct {
	ID          uuid.UUID `json:"id"`
	Labels      []string  `json:"labels,omitempty"`
	Text        string    `json:"text,omitempty"`
	SourceID    string    `json:"source_id,omitempty"`
	Confidence  float64   `json:"confidence,omitempty"`
	Version     uint64    `json:"version,omitempty"`
	ValidFrom   string    `json:"valid_from,omitempty"`
	MatchReason string    `json:"match_reason"`
}

// handleSearch returns recent valid nodes matching text, labels, or source.
// Query params:
//   - ns: namespace (required)
//   - q: case-insensitive content/source query (optional)
//   - labels: comma-separated label filter (optional)
//   - limit: max results, default 10, max 50
func (h *adminHandler) handleSearch(w http.ResponseWriter, r *http.Request) {
	ns := strings.TrimSpace(r.URL.Query().Get("ns"))
	if ns == "" {
		http.Error(w, "missing ns parameter", http.StatusBadRequest)
		return
	}
	ns = h.scopedNamespace(r.Context(), ns)
	limit := 10
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 1 {
			http.Error(w, "invalid limit parameter", http.StatusBadRequest)
			return
		}
		limit = parsed
	}
	if limit > 50 {
		limit = 50
	}
	var labels []string
	if rawLabels := strings.TrimSpace(r.URL.Query().Get("labels")); rawLabels != "" {
		for _, label := range strings.Split(rawLabels, ",") {
			if label = strings.TrimSpace(label); label != "" {
				labels = append(labels, label)
			}
		}
	}
	nodes, err := h.graph.ValidAt(r.Context(), ns, time.Now(), labels)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].TxTime.Equal(nodes[j].TxTime) {
			return nodes[i].ID.String() < nodes[j].ID.String()
		}
		return nodes[i].TxTime.After(nodes[j].TxTime)
	})
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	results := make([]searchResult, 0, min(limit, len(nodes)))
	for _, node := range nodes {
		result, ok := buildSearchResult(node, query)
		if !ok {
			continue
		}
		results = append(results, result)
		if len(results) >= limit {
			break
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"namespace": ns,
		"query":     strings.TrimSpace(r.URL.Query().Get("q")),
		"count":     len(results),
		"results":   results,
	})
}

func buildSearchResult(node core.Node, query string) (searchResult, bool) {
	text := core.NodeText(node)
	sourceID := nodeSourceID(node)
	haystack := strings.ToLower(strings.Join([]string{
		text,
		sourceID,
		strings.Join(node.Labels, " "),
		node.ID.String(),
	}, " "))
	if query != "" && !strings.Contains(haystack, query) {
		return searchResult{}, false
	}
	reason := "recent"
	if query != "" {
		switch {
		case strings.Contains(strings.ToLower(text), query):
			reason = "text"
		case strings.Contains(strings.ToLower(sourceID), query):
			reason = "source"
		case strings.Contains(strings.ToLower(strings.Join(node.Labels, " ")), query):
			reason = "label"
		case strings.Contains(strings.ToLower(node.ID.String()), query):
			reason = "id"
		}
	}
	return searchResult{
		ID:          node.ID,
		Labels:      node.Labels,
		Text:        text,
		SourceID:    sourceID,
		Confidence:  node.Confidence,
		Version:     node.Version,
		ValidFrom:   node.ValidFrom.Format(time.RFC3339),
		MatchReason: reason,
	}, true
}

func nodeSourceID(node core.Node) string {
	if sourceID, ok := node.Properties["source_id"].(string); ok {
		return sourceID
	}
	return ""
}

// handleTimeTravel returns all nodes valid at a given point in time.
// Query params:
//   - ns: namespace (required)
//   - asof: ISO 8601 timestamp (required)
//   - labels: comma-separated label filter (optional)
func parseAdminLimit(raw string, def, maxVal int) int {
	if strings.TrimSpace(raw) == "" {
		return def
	}
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || v <= 0 {
		return def
	}
	if v > maxVal {
		return maxVal
	}
	return v
}
