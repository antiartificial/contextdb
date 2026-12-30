package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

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

func (s *RESTServer) handleReviewEscalationDigests(w http.ResponseWriter, r *http.Request) {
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
	digests, err := h.ReviewEscalationDigests(r.Context(), after)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, reviewEscalationDigestsResponse{Digests: digests})
}

func (s *RESTServer) handleReviewHandoffs(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}
	req, err := parseReviewHandoffRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	h := s.db.Namespace(ns, resolveMode(r.URL.Query().Get("mode")))
	handoffs, err := h.ReviewHandoffs(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, reviewHandoffsResponse{Handoffs: handoffs})
}

func (s *RESTServer) handleReviewHandoffWebhookPlan(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}
	var body reviewHandoffWebhookPlanRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && err != io.EOF {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	req, err := reviewHandoffWebhookRequestFromBody(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	mode := body.Mode
	if mode == "" {
		mode = r.URL.Query().Get("mode")
	}
	h := s.db.Namespace(ns, resolveMode(mode))
	deliveries, err := h.ReviewHandoffWebhookPlan(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, reviewHandoffWebhookPlanResponse{Deliveries: deliveries})
}

func (s *RESTServer) handleReviewHandoffWebhookDeliver(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}
	var body reviewHandoffWebhookPlanRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && err != io.EOF {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	req, err := reviewHandoffWebhookRequestFromBody(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	mode := body.Mode
	if mode == "" {
		mode = r.URL.Query().Get("mode")
	}
	h := s.db.Namespace(ns, resolveMode(mode))
	deliveries, err := h.ReviewHandoffWebhookDeliver(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, reviewHandoffWebhookPlanResponse{Deliveries: deliveries})
}

func (s *RESTServer) handleReviewHandoffWebhookRetry(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}
	var body reviewHandoffWebhookRetryRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && err != io.EOF {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	req, err := reviewHandoffRetryRequestFromBody(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	mode := body.Mode
	if mode == "" {
		mode = r.URL.Query().Get("mode")
	}
	h := s.db.Namespace(ns, resolveMode(mode))
	delivery, err := h.ReviewHandoffWebhookRetry(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, reviewHandoffWebhookRetryResponse{Delivery: delivery})
}

func (s *RESTServer) handleReviewHandoffWebhookReceipts(w http.ResponseWriter, r *http.Request) {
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
	receipts, err := h.ReviewHandoffDeliveryReceipts(r.Context(), after)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, reviewHandoffDeliveryReceiptsResponse{Receipts: receipts})
}

func (s *RESTServer) handleReviewHandoffWebhookRetryCandidates(w http.ResponseWriter, r *http.Request) {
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
	candidates, err := h.ReviewHandoffRetryCandidates(r.Context(), after)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, reviewHandoffRetryCandidatesResponse{Candidates: candidates})
}

func (s *RESTServer) handleReviewHandoffWebhookRetryRecommendations(w http.ResponseWriter, r *http.Request) {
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
	recommendations, err := h.ReviewHandoffRetryRecommendations(r.Context(), after, time.Time{})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, reviewHandoffRetryRecommendationsResponse{Recommendations: recommendations})
}

func (s *RESTServer) handleReviewHandoffWebhookRetryFatigue(w http.ResponseWriter, r *http.Request) {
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
	summaries, err := h.ReviewHandoffRetryFatigueFiltered(r.Context(), client.ReviewHandoffRetryFatigueRequest{
		After:           after,
		Preset:          strings.TrimSpace(r.URL.Query().Get("preset")),
		Owner:           strings.TrimSpace(r.URL.Query().Get("owner")),
		EscalationLevel: strings.TrimSpace(r.URL.Query().Get("escalation_level")),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("format")), "markdown") {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		_, _ = w.Write([]byte(client.ReviewHandoffRetryFatigueMarkdown(summaries)))
		return
	}
	writeJSON(w, http.StatusOK, reviewHandoffRetryFatigueResponse{Summaries: summaries, Presets: client.ReviewHandoffRetryFatiguePresets()})
}

func (s *RESTServer) handleRecordReviewEscalationDigest(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("ns")
	tenant := TenantFromContext(r.Context())
	if tenant != "" {
		ns = tenant + "/" + ns
	}
	var body reviewEscalationDigestRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && err != io.EOF {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	req, err := reviewQueueRequestFromDigestBody(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	h := s.db.Namespace(ns, resolveMode(body.Mode))
	digest, err := h.RecordReviewEscalationDigest(r.Context(), req, body.Note)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, digest)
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

func parseReviewHandoffRequest(r *http.Request) (client.ReviewHandoffRequest, error) {
	var req client.ReviewHandoffRequest
	if raw := strings.TrimSpace(r.URL.Query().Get("after")); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return req, fmt.Errorf("invalid after timestamp: %w", err)
		}
		req.After = t
	}
	req.Owner = strings.TrimSpace(r.URL.Query().Get("owner"))
	req.EscalationLevel = strings.TrimSpace(r.URL.Query().Get("escalation_level"))
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			return req, fmt.Errorf("invalid limit: %w", err)
		}
		req.Limit = parsed
	}
	return req, nil
}

func reviewHandoffWebhookRequestFromBody(body reviewHandoffWebhookPlanRequest) (client.ReviewHandoffWebhookRequest, error) {
	var after time.Time
	if strings.TrimSpace(body.After) != "" {
		parsed, err := time.Parse(time.RFC3339, body.After)
		if err != nil {
			return client.ReviewHandoffWebhookRequest{}, fmt.Errorf("invalid after timestamp: %w", err)
		}
		after = parsed
	}
	return client.ReviewHandoffWebhookRequest{
		ReviewHandoffRequest: client.ReviewHandoffRequest{
			After:           after,
			Owner:           strings.TrimSpace(body.Owner),
			EscalationLevel: strings.TrimSpace(body.EscalationLevel),
			Limit:           body.Limit,
		},
		TargetURL:   strings.TrimSpace(body.TargetURL),
		Secret:      body.Secret,
		MaxAttempts: body.MaxAttempts,
		Execute:     body.Execute,
		Timeout:     time.Duration(body.TimeoutMS) * time.Millisecond,
	}, nil
}

func reviewHandoffRetryRequestFromBody(body reviewHandoffWebhookRetryRequest) (client.ReviewHandoffRetryRequest, error) {
	var after time.Time
	if strings.TrimSpace(body.After) != "" {
		parsed, err := time.Parse(time.RFC3339, body.After)
		if err != nil {
			return client.ReviewHandoffRetryRequest{}, fmt.Errorf("invalid after timestamp: %w", err)
		}
		after = parsed
	}
	digestID, err := uuid.Parse(strings.TrimSpace(body.DigestEventID))
	if err != nil {
		return client.ReviewHandoffRetryRequest{}, fmt.Errorf("invalid digest_event_id: %w", err)
	}
	return client.ReviewHandoffRetryRequest{
		After:         after,
		DigestEventID: digestID,
		TargetURL:     strings.TrimSpace(body.TargetURL),
		Secret:        body.Secret,
		MaxAttempts:   body.MaxAttempts,
		Execute:       body.Execute,
		Timeout:       time.Duration(body.TimeoutMS) * time.Millisecond,
	}, nil
}

func reviewQueueRequestFromDigestBody(body reviewEscalationDigestRequest) (client.ReviewQueueRequest, error) {
	var after time.Time
	if strings.TrimSpace(body.After) != "" {
		parsed, err := time.Parse(time.RFC3339, body.After)
		if err != nil {
			return client.ReviewQueueRequest{}, fmt.Errorf("invalid after timestamp: %w", err)
		}
		after = parsed
	}
	return client.ReviewQueueRequest{
		After:                           after,
		LowConfidenceThreshold:          body.LowConfidenceThreshold,
		SourceTrustThreshold:            body.SourceTrustThreshold,
		SourceTrustDropThreshold:        body.SourceTrustDropThreshold,
		SourceRefutationThreshold:       body.SourceRefutationThreshold,
		EscalationAfter:                 time.Duration(body.EscalationAfterHours * float64(time.Hour)),
		SourceAnomalyEscalationPriority: body.SourceAnomalyEscalationPriority,
		Types:                           body.Types,
		SourceID:                        body.SourceID,
		Status:                          body.Status,
		Owner:                           body.Owner,
		Limit:                           body.Limit,
	}, nil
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
