package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/antiartificial/contextdb/pkg/client"
)

func (s *RESTServer) handleReviewQueue(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}

	req, err := parseReviewQueueRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	h := s.db.Namespace(ns, resolveMode(r.URL.Query().Get("mode")))
	items, err := h.ReviewQueue(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, reviewQueueResponse{Items: items})
}

func (s *RESTServer) handleReviewEscalations(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}
	req, err := parseReviewQueueRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	h := s.db.Namespace(ns, resolveMode(r.URL.Query().Get("mode")))
	digest, err := h.ReviewEscalationDigest(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, reviewEscalationDigestResponse{Digest: digest})
}

func parseReviewQueueRequest(r *http.Request) (client.ReviewQueueRequest, error) {
	var req client.ReviewQueueRequest
	if raw := strings.TrimSpace(r.URL.Query().Get("after")); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return req, fmt.Errorf("invalid after timestamp: %w", err)
		}
		req.After = t
	}
	var err error
	if req.LowConfidenceThreshold, err = parseOptionalFloatQuery(r, "low_confidence_threshold"); err != nil {
		return req, err
	}
	if req.SourceTrustThreshold, err = parseOptionalFloatQuery(r, "source_trust_threshold"); err != nil {
		return req, err
	}
	if req.SourceTrustDropThreshold, err = parseOptionalFloatQuery(r, "source_trust_drop_threshold"); err != nil {
		return req, err
	}
	if req.SourceAnomalyEscalationPriority, err = parseOptionalFloatQuery(r, "source_anomaly_escalation_priority"); err != nil {
		return req, err
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("source_refutation_threshold")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return req, fmt.Errorf("invalid source_refutation_threshold: %w", err)
		}
		req.SourceRefutationThreshold = parsed
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("escalation_after_hours")); raw != "" {
		parsed, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return req, fmt.Errorf("invalid escalation_after_hours: %w", err)
		}
		req.EscalationAfter = time.Duration(parsed * float64(time.Hour))
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return req, fmt.Errorf("invalid limit: %w", err)
		}
		req.Limit = parsed
	}
	req.Types = parseCommaList(r.URL.Query().Get("type"))
	req.SourceID = strings.TrimSpace(r.URL.Query().Get("source_id"))
	req.Status = strings.TrimSpace(r.URL.Query().Get("status"))
	req.Owner = strings.TrimSpace(r.URL.Query().Get("owner"))
	return req, nil
}

func parseOptionalFloatQuery(r *http.Request, name string) (float64, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return 0, nil
	}
	parsed, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", name, err)
	}
	return parsed, nil
}

func parseCommaList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func (s *RESTServer) handleReviewDecisions(w http.ResponseWriter, r *http.Request) {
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
	decisions, err := h.ReviewDecisions(r.Context(), after)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, reviewDecisionsResponse{Decisions: decisions})
}

func (s *RESTServer) handleRecordReviewDecision(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}

	var req reviewDecisionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && err != io.EOF {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var recheckAt time.Time
	if req.RecheckAt != nil {
		recheckAt = *req.RecheckAt
	}

	h := s.db.Namespace(ns, resolveMode(req.Mode))
	decision, err := h.RecordReviewDecision(r.Context(), client.ReviewDecisionRequest{
		ReviewID:  req.ReviewID,
		Status:    req.Status,
		Owner:     req.Owner,
		Decision:  req.Decision,
		Note:      req.Note,
		RecheckAt: recheckAt,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, decision)
}
