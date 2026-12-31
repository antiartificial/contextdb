package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/antiartificial/contextdb/pkg/client"
)

func (s *RESTServer) registerBranchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/namespaces/{ns}/branches/{branchID}/write", s.handleBranchWrite)
	mux.HandleFunc("POST /v1/namespaces/{ns}/branches/{branchID}/retrieve", s.handleBranchRetrieve)
	mux.HandleFunc("GET /v1/namespaces/{ns}/branches/{branchID}/diff", s.handleBranchDiff)
	mux.HandleFunc("POST /v1/namespaces/{ns}/branches/{branchID}/endorse", s.handleBranchEndorse)
	mux.HandleFunc("GET /v1/namespaces/{ns}/branches/{branchID}/endorsements", s.handleBranchEndorsements)
	mux.HandleFunc("POST /v1/namespaces/{ns}/branches/{branchID}/promote", s.handleBranchPromote)
	mux.HandleFunc("DELETE /v1/namespaces/{ns}/branches/{branchID}", s.handleBranchDiscard)
}

func (s *RESTServer) handleBranchWrite(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	branchID := strings.TrimSpace(r.PathValue("branchID"))
	if branchID == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("branchID is required"))
		return
	}
	var req writeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	props := make(map[string]any, len(req.Properties))
	for k, v := range req.Properties {
		props[k] = v
	}
	branch := s.db.Branch(ns, branchID, resolveMode(req.Mode))
	writeReq := client.WriteRequest{
		Content:    req.Content,
		SourceID:   req.SourceID,
		Labels:     req.Labels,
		Properties: props,
		Vector:     req.Vector,
		ModelID:    req.ModelID,
		Confidence: req.Confidence,
		Dedup:      req.Dedup,
		SkipDedup:  req.SkipDedup,
		Provenance: req.Provenance,
	}
	if req.ValidFrom != nil {
		writeReq.ValidFrom = *req.ValidFrom
	}
	res, err := branch.Write(r.Context(), writeReq)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	conflictIDs := make([]string, len(res.ConflictIDs))
	for i, id := range res.ConflictIDs {
		conflictIDs[i] = id.String()
	}
	writeJSON(w, http.StatusOK, writeResponse{
		NodeID:      res.NodeID.String(),
		Admitted:    res.Admitted,
		Reason:      res.Reason,
		ConflictIDs: conflictIDs,
	})
}

func (s *RESTServer) handleBranchRetrieve(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	branchID := strings.TrimSpace(r.PathValue("branchID"))
	var req struct {
		retrieveRequest
		Mode string `json:"mode,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	mode := req.Mode
	if mode == "" {
		mode = r.URL.Query().Get("mode")
	}
	retReq := client.RetrieveRequest{
		Vector:           req.Vector,
		Text:             req.Text,
		TopK:             req.TopK,
		MaxTokens:        req.MaxTokens,
		Labels:           req.Labels,
		IncludeSourceIDs: req.IncludeSourceIDs,
		ExcludeSourceIDs: req.ExcludeSourceIDs,
	}
	if req.AsOf != nil {
		retReq.AsOf = *req.AsOf
	}
	branch := s.db.Branch(ns, branchID, resolveMode(mode))
	if req.MaxTokens > 0 {
		budgeted, err := branch.RetrieveBudgeted(r.Context(), retReq)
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
	results, err := branch.Retrieve(r.Context(), retReq)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	resp := retrieveResponse{Results: make([]scoredNodeResponse, len(results))}
	for i, item := range results {
		resp.Results[i] = newScoredNodeResponse(item)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *RESTServer) handleBranchDiff(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	branchID := strings.TrimSpace(r.PathValue("branchID"))
	diff, err := s.db.Branch(ns, branchID, resolveMode(r.URL.Query().Get("mode"))).Diff(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, diff)
}

func (s *RESTServer) handleBranchPromote(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	branchID := strings.TrimSpace(r.PathValue("branchID"))
	var opts client.BranchPromoteOptions
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&opts)
	}
	res, err := s.db.Branch(ns, branchID, resolveMode(r.URL.Query().Get("mode"))).Promote(r.Context(), opts)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	status := http.StatusOK
	if !res.Promoted {
		status = http.StatusConflict
	}
	writeJSON(w, status, res)
}

func (s *RESTServer) handleBranchEndorse(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	branchID := strings.TrimSpace(r.PathValue("branchID"))
	var req struct {
		AgentID string `json:"agent_id"`
		Note    string `json:"note,omitempty"`
		Mode    string `json:"mode,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	mode := req.Mode
	if mode == "" {
		mode = r.URL.Query().Get("mode")
	}
	endorsements, err := s.db.Branch(ns, branchID, resolveMode(mode)).Endorse(r.Context(), req.AgentID, req.Note)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"branch_id":         branchID,
		"endorsement_count": len(endorsements),
		"endorsements":      endorsements,
	})
}

func (s *RESTServer) handleBranchEndorsements(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	branchID := strings.TrimSpace(r.PathValue("branchID"))
	endorsements, err := s.db.Branch(ns, branchID, resolveMode(r.URL.Query().Get("mode"))).Endorsements(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"branch_id":         branchID,
		"endorsement_count": len(endorsements),
		"endorsements":      endorsements,
	})
}

func (s *RESTServer) handleBranchDiscard(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	branchID := strings.TrimSpace(r.PathValue("branchID"))
	reason := r.URL.Query().Get("reason")
	count, err := s.db.Branch(ns, branchID, resolveMode(r.URL.Query().Get("mode"))).Discard(r.Context(), reason)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"discarded": count, "branch_id": branchID})
}
