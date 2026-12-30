package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/compact"
	"github.com/antiartificial/contextdb/internal/dsl"
	"github.com/antiartificial/contextdb/internal/retrieval"
	"github.com/antiartificial/contextdb/internal/store"
)

func (s *RESTServer) handleDSLQuery(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	var req struct {
		Query string `json:"query"`
		Mode  string `json:"mode,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(req.Query) == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("query is required"))
		return
	}
	parsed, err := dsl.Parse(req.Query)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	retReq := dsl.ToRetrieveRequest(parsed)
	h := s.db.Namespace(ns, resolveMode(req.Mode))
	results, err := h.Retrieve(r.Context(), retReq)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	filtered := dsl.FilterClientResults(results, parsed)
	writeJSON(w, http.StatusOK, map[string]any{
		"namespace": ns,
		"query":     req.Query,
		"count":     len(filtered),
		"results":   filtered,
	})
}

func (s *RESTServer) handleBeliefDiff(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	graph, _, _, _ := s.db.Stores()
	diff, err := retrieval.ComputeBeliefDiff(r.Context(), graph, ns, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, diff)
}

func (s *RESTServer) handleGDPRErase(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	var req struct {
		SourceID    string `json:"source_id"`
		Reason      string `json:"reason"`
		EffectiveAt string `json:"effective_at,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(req.SourceID) == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("source_id is required"))
		return
	}
	var effectiveAt time.Time
	if strings.TrimSpace(req.EffectiveAt) != "" {
		parsed, err := time.Parse(time.RFC3339, req.EffectiveAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("invalid effective_at: %w", err))
			return
		}
		effectiveAt = parsed
	}
	graph, vecs, kv, log := s.db.Stores()
	proc := compact.NewGDPRProcessor(graph, vecs, kv, log)
	report, err := proc.ProcessErasure(r.Context(), compact.ErasureRequest{
		Namespace:   ns,
		SourceID:    req.SourceID,
		Reason:      req.Reason,
		EffectiveAt: effectiveAt,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	signer, err := compact.NewEd25519ErasureSigner("contextdb-gdpr-ed25519", nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	cert, err := signer.Sign(report, req.Reason)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		*compact.ErasureReport
		Certificate *compact.ErasureCertificate `json:"certificate"`
	}{
		ErasureReport: report,
		Certificate:   cert,
	})
}

func (s *RESTServer) handleVerifyGDPRCertificate(w http.ResponseWriter, r *http.Request) {
	var cert compact.ErasureCertificate
	if err := json.NewDecoder(r.Body).Decode(&cert); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := compact.VerifyErasureCertificateEd25519(&cert, nil); err != nil {
		writeJSON(w, http.StatusConflict, map[string]any{"valid": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"valid": true, "certificate_id": cert.CertificateID})
}

func (s *RESTServer) handleRetractNode(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	nodeID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid node id: %w", err))
		return
	}
	var req struct {
		Reason   string `json:"reason"`
		MaxDepth int    `json:"max_depth,omitempty"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	graph, _, _, _ := s.db.Stores()
	res, err := compact.NewBulkRetractor(graph).CascadeRetract(r.Context(), ns, nodeID, req.Reason, req.MaxDepth)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *RESTServer) handleAuditVerify(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	_, _, _, evlog := s.db.Stores()
	report, err := store.VerifyAuditChain(r.Context(), evlog, ns)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	status := http.StatusOK
	if !report.Valid {
		status = http.StatusConflict
	}
	writeJSON(w, status, report)
}

func (s *RESTServer) handleGetCalibration(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	_, _, kv, _ := s.db.Stores()
	snap, err := compact.LoadCalibrationSnapshot(r.Context(), kv, ns)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if snap == nil {
		writeJSON(w, http.StatusOK, map[string]any{"namespace": ns, "fitted": false})
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *RESTServer) handleFitCalibration(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	_, _, kv, evlog := s.db.Stores()
	worker := compact.NewCalibrationWorker(evlog, kv, 10, nil)
	snap, err := worker.FitNamespace(r.Context(), ns)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}
