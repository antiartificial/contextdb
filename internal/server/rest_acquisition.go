package server

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/antiartificial/contextdb/pkg/client"
)

func (s *RESTServer) handleKnowledgeGaps(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}

	var req gapRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && err != io.EOF {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	h := s.db.Namespace(ns, resolveMode(req.Mode))
	report, err := h.KnowledgeGaps(r.Context(), client.GapRequest{
		TopK:       req.TopK,
		MinGapSize: req.MinGapSize,
		MaxGaps:    req.MaxGaps,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, newGapReportResponse(report))
}

func (s *RESTServer) handleAcquisitionPlan(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}

	var req acquisitionPlanRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && err != io.EOF {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	h := s.db.Namespace(ns, resolveMode(req.Mode))
	plan, err := h.AcquisitionPlan(r.Context(), client.AcquisitionPlanRequest{
		TopK:       req.TopK,
		MinGapSize: req.MinGapSize,
		MaxGaps:    req.MaxGaps,
		Budget:     req.Budget,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *RESTServer) handleAcquisitionExecute(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}

	var req acquisitionExecuteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && err != io.EOF {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	h := s.db.Namespace(ns, resolveMode(req.Mode))
	execReq := client.AcquisitionExecutionRequest{
		AcquisitionPlanRequest: client.AcquisitionPlanRequest{
			TopK:       req.TopK,
			MinGapSize: req.MinGapSize,
			MaxGaps:    req.MaxGaps,
			Budget:     req.Budget,
		},
		TaskIDs:               req.TaskIDs,
		Connectors:            req.Connectors,
		AllowedSourceIDs:      req.AllowedSourceIDs,
		MaxResults:            req.MaxResults,
		MaxAttempts:           req.MaxAttempts,
		Execute:               req.Execute,
		ReviewBeforeAdmission: req.ReviewBeforeAdmission,
	}
	var plan *client.AcquisitionExecutionPlan
	var err error
	if req.Execute {
		plan, err = h.AcquisitionExecutionExecute(r.Context(), execReq)
	} else {
		plan, err = h.AcquisitionExecutionPreview(r.Context(), execReq)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *RESTServer) handleAcquisitionReceipts(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}
	after, ok := parseQueryTime(w, r, "after")
	if !ok {
		return
	}
	h := s.db.Namespace(ns, resolveMode(r.URL.Query().Get("mode")))
	receipts, err := h.AcquisitionExecutionReceipts(r.Context(), after)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, acquisitionReceiptsResponse{Receipts: receipts})
}

func (s *RESTServer) handleAcquisitionRetryCandidates(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}
	after, ok := parseQueryTime(w, r, "after")
	if !ok {
		return
	}
	h := s.db.Namespace(ns, resolveMode(r.URL.Query().Get("mode")))
	candidates, err := h.AcquisitionRetryCandidates(r.Context(), after)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, acquisitionRetryCandidatesResponse{Candidates: candidates})
}

func (s *RESTServer) handleAcquisitionRetryRecommendations(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}
	after, ok := parseQueryTime(w, r, "after")
	if !ok {
		return
	}
	now, ok := parseQueryTime(w, r, "now")
	if !ok {
		return
	}
	h := s.db.Namespace(ns, resolveMode(r.URL.Query().Get("mode")))
	recommendations, err := h.AcquisitionRetryRecommendations(r.Context(), after, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, acquisitionRetryRecommendationsResponse{Recommendations: recommendations})
}
