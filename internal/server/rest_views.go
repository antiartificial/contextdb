package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/antiartificial/contextdb/pkg/client"
)

type viewLayerRequest struct {
	Namespace string  `json:"namespace"`
	Weight    float64 `json:"weight,omitempty"`
	Mode      string  `json:"mode,omitempty"`
}

type viewRetrieveHTTPRequest struct {
	Layers []viewLayerRequest `json:"layers"`
	retrieveRequest
}

type viewScoredNodeResponse struct {
	scoredNodeResponse
	LayerNamespace string  `json:"layer_namespace"`
	LayerWeight    float64 `json:"layer_weight"`
	RawScore       float64 `json:"raw_score"`
}

type viewRetrieveResponse struct {
	Results        []viewScoredNodeResponse `json:"results"`
	TokenBudget    int                      `json:"token_budget,omitempty"`
	TokensUsed     int                      `json:"tokens_used,omitempty"`
	CountingMethod string                   `json:"counting_method,omitempty"`
	OmittedCount   int                      `json:"omitted_count,omitempty"`
	Truncated      bool                     `json:"truncated,omitempty"`
}

func (s *RESTServer) registerViewRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/views/retrieve", s.handleViewRetrieve)
}

func (s *RESTServer) handleViewRetrieve(w http.ResponseWriter, r *http.Request) {
	var req viewRetrieveHTTPRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if len(req.Layers) == 0 {
		writeError(w, http.StatusBadRequest, fmt.Errorf("layers is required"))
		return
	}

	callerTenant := TenantFromContext(r.Context())
	layers := make([]client.ViewLayer, 0, len(req.Layers))
	for i, l := range req.Layers {
		ns := strings.TrimSpace(l.Namespace)
		if ns == "" {
			writeError(w, http.StatusBadRequest, fmt.Errorf("layer %d namespace is required", i))
			return
		}
		if callerTenant != "" && strings.Contains(ns, "/") && !strings.HasPrefix(ns, callerTenant+"/") {
			writeError(w, http.StatusForbidden, fmt.Errorf("cross-tenant namespace access denied"))
			return
		}
		scoped := scopeNamespace(r.Context(), ns)
		if callerTenant != "" && strings.HasPrefix(ns, callerTenant+"/") {
			scoped = ns
		}
		layers = append(layers, client.ViewLayer{
			Namespace: scoped,
			Weight:    l.Weight,
			Mode:      resolveMode(l.Mode),
		})
	}

	retReq := client.RetrieveRequest{
		Vector:           req.Vector,
		Vectors:          req.Vectors,
		Text:             req.Text,
		TopK:             req.TopK,
		CandidateK:       req.CandidateK,
		RerankK:          req.RerankK,
		Labels:           req.Labels,
		IncludeSourceIDs: req.IncludeSourceIDs,
		ExcludeSourceIDs: req.ExcludeSourceIDs,
		MaxTokens:        req.MaxTokens,
	}
	if req.AsOf != nil {
		retReq.AsOf = *req.AsOf
	}
	if req.ValidAt != nil {
		retReq.ValidAt = *req.ValidAt
	}
	if req.KnownAt != nil {
		retReq.KnownAt = *req.KnownAt
	}

	view := s.db.View(layers...)
	if req.MaxTokens > 0 {
		budgeted, err := view.RetrieveBudgeted(r.Context(), retReq)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		resp := viewRetrieveResponse{
			Results:        make([]viewScoredNodeResponse, len(budgeted.Results)),
			TokenBudget:    budgeted.TokenBudget,
			TokensUsed:     budgeted.TokensUsed,
			CountingMethod: budgeted.CountingMethod,
			OmittedCount:   budgeted.OmittedCount,
			Truncated:      budgeted.Truncated,
		}
		for i, item := range budgeted.Results {
			resp.Results[i] = newViewScoredNodeResponse(item)
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}

	results, err := view.Retrieve(r.Context(), retReq)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	resp := viewRetrieveResponse{Results: make([]viewScoredNodeResponse, len(results))}
	for i, item := range results {
		resp.Results[i] = newViewScoredNodeResponse(item)
	}
	writeJSON(w, http.StatusOK, resp)
}

func newViewScoredNodeResponse(item client.ViewResult) viewScoredNodeResponse {
	return viewScoredNodeResponse{
		scoredNodeResponse: newScoredNodeResponse(item.Result),
		LayerNamespace:     item.LayerNamespace,
		LayerWeight:        item.LayerWeight,
		RawScore:           item.RawScore,
	}
}
