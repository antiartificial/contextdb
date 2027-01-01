package server

import (
	"encoding/json"
	"fmt"
	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/ingest"
	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/internal/store"
	"github.com/antiartificial/contextdb/pkg/client"
	"github.com/google/uuid"
	"net/http"
	"strings"
	"time"
)

func (s *RESTServer) handleWrite(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}

	var req writeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	mode := resolveMode(req.Mode)
	h := s.db.Namespace(ns, mode)

	props := make(map[string]any)
	for k, v := range req.Properties {
		props[k] = v
	}

	var validFrom time.Time
	if req.ValidFrom != nil {
		validFrom = *req.ValidFrom
	}

	result, err := h.Write(r.Context(), client.WriteRequest{
		Content:    req.Content,
		SourceID:   req.SourceID,
		Labels:     req.Labels,
		Properties: props,
		Vector:     req.Vector,
		ModelID:    req.ModelID,
		Confidence: req.Confidence,
		ValidFrom:  validFrom,
		MemType:    core.MemoryType(req.MemType),
		Dedup:      req.Dedup,
		SkipDedup:  req.SkipDedup,
		Provenance: req.Provenance,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	conflictIDs := make([]string, len(result.ConflictIDs))
	for i, id := range result.ConflictIDs {
		conflictIDs[i] = id.String()
	}

	if result.Admitted && s.broker != nil {
		payload, _ := json.Marshal(map[string]any{
			"node_id":   result.NodeID.String(),
			"source_id": req.SourceID,
		})
		_ = s.broker.PublishEvent(r.Context(), store.Event{
			ID:        uuid.New(),
			Namespace: ns,
			Type:      store.EventNodeUpsert,
			Payload:   payload,
			TxTime:    time.Now().UTC(),
		})
	}

	writeJSON(w, http.StatusOK, writeResponse{
		NodeID:      result.NodeID.String(),
		Admitted:    result.Admitted,
		Reason:      result.Reason,
		ConflictIDs: conflictIDs,
	})
}

func (s *RESTServer) handleRetrieve(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}

	var req retrieveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	h := s.db.Namespace(ns, namespace.ModeGeneral)

	var seedIDs []uuid.UUID
	for _, s := range req.SeedIDs {
		id, err := uuid.Parse(s)
		if err != nil {
			continue
		}
		seedIDs = append(seedIDs, id)
	}

	var sp core.ScoreParams
	if req.ScoreParams != nil {
		sp = core.ScoreParams{
			SimilarityWeight: req.ScoreParams.SimilarityWeight,
			ConfidenceWeight: req.ScoreParams.ConfidenceWeight,
			RecencyWeight:    req.ScoreParams.RecencyWeight,
			UtilityWeight:    req.ScoreParams.UtilityWeight,
			DecayAlpha:       req.ScoreParams.DecayAlpha,
		}
	}

	var asOf time.Time
	if req.AsOf != nil {
		asOf = *req.AsOf
	}
	var validAt, knownAt time.Time
	if req.ValidAt != nil {
		validAt = *req.ValidAt
	}
	if req.KnownAt != nil {
		knownAt = *req.KnownAt
	}

	clientReq := client.RetrieveRequest{
		Vector:           req.Vector,
		Vectors:          req.Vectors,
		Text:             req.Text,
		SeedIDs:          seedIDs,
		TopK:             req.TopK,
		CandidateK:       req.CandidateK,
		RerankK:          req.RerankK,
		Labels:           req.Labels,
		ScoreParams:      sp,
		AsOf:             asOf,
		ValidAt:          validAt,
		KnownAt:          knownAt,
		IncludeSourceIDs: req.IncludeSourceIDs,
		ExcludeSourceIDs: req.ExcludeSourceIDs,
		MaxTokens:        req.MaxTokens,
	}

	if req.MaxTokens > 0 {
		budgeted, err := h.RetrieveBudgeted(r.Context(), clientReq)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		resp := retrieveResponse{
			Results:        make([]scoredNodeResponse, len(budgeted.Results)),
			TokenBudget:    budgeted.TokenBudget,
			TokensUsed:     budgeted.TokensUsed,
			CountingMethod: budgeted.CountingMethod,
			OmittedCount:   budgeted.OmittedCount,
			Truncated:      budgeted.Truncated,
		}
		for i, item := range budgeted.Results {
			resp.Results[i] = newScoredNodeResponse(item)
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}

	results, err := h.Retrieve(r.Context(), clientReq)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	resp := retrieveResponse{Results: make([]scoredNodeResponse, len(results))}
	for i, r := range results {
		resp.Results[i] = newScoredNodeResponse(r)
	}

	writeJSON(w, http.StatusOK, resp)
}

func (s *RESTServer) handleExplainRank(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}

	var req explainRankRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	nodeID, err := uuid.Parse(req.NodeID)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid node_id: %w", err))
		return
	}
	otherNodeID, err := uuid.Parse(req.OtherNodeID)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid other_node_id: %w", err))
		return
	}

	var sp core.ScoreParams
	if req.ScoreParams != nil {
		sp = core.ScoreParams{
			SimilarityWeight: req.ScoreParams.SimilarityWeight,
			ConfidenceWeight: req.ScoreParams.ConfidenceWeight,
			RecencyWeight:    req.ScoreParams.RecencyWeight,
			UtilityWeight:    req.ScoreParams.UtilityWeight,
			DecayAlpha:       req.ScoreParams.DecayAlpha,
		}
	}

	var asOf time.Time
	if req.AsOf != nil {
		asOf = *req.AsOf
	}

	h := s.db.Namespace(ns, resolveMode(req.Mode))
	explanation, err := h.ExplainRank(r.Context(), client.ExplainRankRequest{
		NodeID:      nodeID,
		OtherNodeID: otherNodeID,
		Text:        req.Text,
		Vector:      req.Vector,
		ScoreParams: sp,
		AsOf:        asOf,
		MaxDepth:    req.MaxDepth,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, explanation)
}

func (s *RESTServer) handleIngest(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}

	var req ingestRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	mode := resolveMode(req.Mode)
	h := s.db.Namespace(ns, mode)

	result, err := h.IngestText(r.Context(), req.Text, req.SourceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, ingestResponse{
		NodesWritten: result.NodesWritten,
		EdgesWritten: result.EdgesWritten,
		Rejected:     result.Rejected,
	})
}

func (s *RESTServer) handleGetNode(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}
	idStr := r.PathValue("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid node id: %w", err))
		return
	}

	// Direct graph store access via the DB's namespace handle
	h := s.db.Namespace(ns, namespace.ModeGeneral)
	_ = h // namespace handle ensures the ns exists

	// Use retrieve with empty vector and the node ID as seed
	results, err := h.Retrieve(r.Context(), client.RetrieveRequest{
		SeedIDs: []uuid.UUID{id},
		TopK:    1,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if len(results) == 0 {
		writeError(w, http.StatusNotFound, fmt.Errorf("node not found"))
		return
	}

	writeJSON(w, http.StatusOK, newScoredNodeResponse(results[0]))
}

func (s *RESTServer) handleLabelSource(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}

	var req labelSourceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	mode := resolveMode(req.Mode)
	h := s.db.Namespace(ns, mode)

	if err := h.LabelSource(r.Context(), req.ExternalID, req.Labels); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *RESTServer) handleConsensus(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}

	claimIDStr := r.PathValue("claimID")
	claimID, err := uuid.Parse(claimIDStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid claim id: %w", err))
		return
	}

	graph, _, _, _ := s.db.Stores()
	resolver := ingest.NewConsensusResolver(graph, nil)
	resolver.Namespace = ns

	estimate, err := resolver.ResolveTruth(r.Context(), claimID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, consensusResponse{
		ClaimID:     estimate.ClaimID.String(),
		Probability: estimate.Probability,
		Confidence:  estimate.Confidence,
		SourceCount: estimate.SourceCount,
		Method:      estimate.Method,
	})
}

func (s *RESTServer) handleValidateClaim(w http.ResponseWriter, r *http.Request) {
	s.handleFeedback(w, r, "validate")
}

func (s *RESTServer) handleRefuteClaim(w http.ResponseWriter, r *http.Request) {
	s.handleFeedback(w, r, "refute")
}

func (s *RESTServer) handleMarkUseful(w http.ResponseWriter, r *http.Request) {
	s.handleFeedback(w, r, "useful")
}

func (s *RESTServer) handleMarkStale(w http.ResponseWriter, r *http.Request) {
	s.handleFeedback(w, r, "stale")
}

func (s *RESTServer) handleRetractSourceAssertion(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	if tenant := TenantFromContext(r.Context()); tenant != "" {
		ns = tenant + "/" + ns
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid node id: %w", err))
		return
	}
	var req retractSourceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(req.SourceID) == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("source_id is required"))
		return
	}
	var effectiveAt time.Time
	if req.EffectiveAt != nil {
		effectiveAt = *req.EffectiveAt
	}
	if err := s.db.Namespace(ns, namespace.ModeGeneral).RetractSourceAssertion(r.Context(), id, req.SourceID, req.Reason, effectiveAt); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *RESTServer) handleFeedback(w http.ResponseWriter, r *http.Request, action string) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}
	nodeID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid node id: %w", err))
		return
	}

	var req feedbackRequest
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}

	h := s.db.Namespace(ns, resolveMode(req.Mode))
	var result client.FeedbackResult
	switch action {
	case "validate":
		result, err = h.ValidateClaim(r.Context(), nodeID)
	case "refute":
		result, err = h.RefuteClaim(r.Context(), nodeID, req.Reason)
	case "useful":
		result, err = h.MarkUseful(r.Context(), nodeID, req.Quality)
	case "stale":
		result, err = h.MarkStale(r.Context(), nodeID, req.Reason)
	default:
		err = fmt.Errorf("unknown feedback action %q", action)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, newFeedbackResponse(result))
}

func (s *RESTServer) handleFeedbackEvents(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}

	var after time.Time
	if raw := strings.TrimSpace(r.URL.Query().Get("after")); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("invalid after timestamp: %w", err))
			return
		}
		after = t
	}

	h := s.db.Namespace(ns, resolveMode(r.URL.Query().Get("mode")))
	events, err := h.FeedbackEvents(r.Context(), after)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

func (s *RESTServer) handleSourceTrustTimeline(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}
	sourceID := r.PathValue("sourceID")
	if sourceID == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("missing source id"))
		return
	}

	var after time.Time
	if raw := strings.TrimSpace(r.URL.Query().Get("after")); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("invalid after timestamp: %w", err))
			return
		}
		after = t
	}

	h := s.db.Namespace(ns, resolveMode(r.URL.Query().Get("mode")))
	points, err := h.SourceTrustTimeline(r.Context(), sourceID, after)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"source_id": sourceID,
		"points":    points,
	})
}

func (s *RESTServer) handleNarrative(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}
	nodeID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid node id: %w", err))
		return
	}

	h := s.db.Namespace(ns, resolveMode(r.URL.Query().Get("mode")))
	report, err := h.Explain(r.Context(), nodeID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if report == nil {
		writeError(w, http.StatusNotFound, fmt.Errorf("node not found"))
		return
	}
	writeJSON(w, http.StatusOK, newNarrativeReportResponse(report))
}
