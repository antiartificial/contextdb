package admin

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/pkg/client"
)


func (h *adminHandler) handleTimeTravel(w http.ResponseWriter, r *http.Request) {
	ns := r.URL.Query().Get("ns")
	if ns == "" {
		http.Error(w, "missing ns parameter", http.StatusBadRequest)
		return
	}
	ns = h.scopedNamespace(r.Context(), ns)

	asofStr := r.URL.Query().Get("asof")
	if asofStr == "" {
		http.Error(w, "missing asof parameter", http.StatusBadRequest)
		return
	}

	asof, err := parseTime(asofStr)
	if err != nil {
		http.Error(w, "invalid asof format (use RFC3339 or YYYY-MM-DD)", http.StatusBadRequest)
		return
	}

	var labels []string
	if l := r.URL.Query().Get("labels"); l != "" {
		labels = strings.Split(l, ",")
	}
	limit := parseAdminLimit(r.URL.Query().Get("limit"), 200, 1000)

	nodes, err := h.graph.ValidAt(r.Context(), ns, asof, labels)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	total := len(nodes)
	if len(nodes) > limit {
		nodes = nodes[:limit]
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"namespace":   ns,
		"as_of":       asof.Format(time.RFC3339),
		"count":       len(nodes),
		"total_count": total,
		"truncated":   total > len(nodes),
		"nodes":       nodes,
	})
}

// handleDiff returns what changed between two points in time.
// Query params:
//   - ns: namespace (required)
//   - from: RFC3339 or YYYY-MM-DD start time (required)
//   - to: RFC3339 or YYYY-MM-DD end time (required)
func (h *adminHandler) handleDiff(w http.ResponseWriter, r *http.Request) {
	ns := r.URL.Query().Get("ns")
	if ns == "" {
		http.Error(w, "missing ns parameter", http.StatusBadRequest)
		return
	}
	ns = h.scopedNamespace(r.Context(), ns)

	fromStr := r.URL.Query().Get("from")
	if fromStr == "" {
		http.Error(w, "missing from parameter", http.StatusBadRequest)
		return
	}

	toStr := r.URL.Query().Get("to")
	if toStr == "" {
		http.Error(w, "missing to parameter", http.StatusBadRequest)
		return
	}

	from, err := parseTime(fromStr)
	if err != nil {
		http.Error(w, "invalid from format (use RFC3339 or YYYY-MM-DD)", http.StatusBadRequest)
		return
	}

	to, err := parseTime(toStr)
	if err != nil {
		http.Error(w, "invalid to format (use RFC3339 or YYYY-MM-DD)", http.StatusBadRequest)
		return
	}
	limit := parseAdminLimit(r.URL.Query().Get("limit"), 200, 1000)

	diffs, err := h.graph.Diff(r.Context(), ns, from, to)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	total := len(diffs)
	if len(diffs) > limit {
		diffs = diffs[:limit]
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"namespace":   ns,
		"from":        from.Format(time.RFC3339),
		"to":          to.Format(time.RFC3339),
		"count":       len(diffs),
		"total_count": total,
		"truncated":   total > len(diffs),
		"changes":     diffs,
	})
}

func (h *adminHandler) handleReviewQueue(w http.ResponseWriter, r *http.Request) {
	ns := strings.TrimSpace(r.URL.Query().Get("ns"))
	if ns == "" {
		ns = "default"
	}
	ns = h.scopedNamespace(r.Context(), ns)
	limit := parseAdminLimit(r.URL.Query().Get("limit"), 50, 200)
	items, err := h.db.Namespace(ns, "").ReviewQueue(r.Context(), client.ReviewQueueRequest{
		Status:   strings.TrimSpace(r.URL.Query().Get("status")),
		Owner:    strings.TrimSpace(r.URL.Query().Get("owner")),
		SourceID: strings.TrimSpace(r.URL.Query().Get("source_id")),
		Limit:    limit,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"namespace": ns, "items": items})
}

func (h *adminHandler) handleReviewDecision(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Namespace string `json:"namespace"`
		ReviewID  string `json:"review_id"`
		Status    string `json:"status"`
		Owner     string `json:"owner,omitempty"`
		Decision  string `json:"decision,omitempty"`
		Note      string `json:"note,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ns := strings.TrimSpace(req.Namespace)
	if ns == "" {
		ns = "default"
	}
	ns = h.scopedNamespace(r.Context(), ns)
	dec, err := h.db.Namespace(ns, "").RecordReviewDecision(r.Context(), client.ReviewDecisionRequest{
		ReviewID: req.ReviewID,
		Status:   req.Status,
		Owner:    req.Owner,
		Decision: req.Decision,
		Note:     req.Note,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(dec)
}

func (h *adminHandler) handleAcquisitionCandidates(w http.ResponseWriter, r *http.Request) {
	ns := strings.TrimSpace(r.URL.Query().Get("ns"))
	if ns == "" {
		ns = "default"
	}
	ns = h.scopedNamespace(r.Context(), ns)
	candidates, err := h.db.Namespace(ns, "").AcquisitionReviewCandidates(r.Context(), time.Time{})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"namespace": ns, "candidates": candidates})
}

func (h *adminHandler) handleAcquisitionCandidateDecision(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Namespace string `json:"namespace"`
		Actor     string `json:"actor"`
		Note      string `json:"note"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	ns := strings.TrimSpace(req.Namespace)
	if ns == "" {
		ns = strings.TrimSpace(r.URL.Query().Get("ns"))
	}
	if ns == "" {
		ns = "default"
	}
	ns = h.scopedNamespace(r.Context(), ns)
	candID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid candidate id", http.StatusBadRequest)
		return
	}
	action := strings.ToLower(strings.TrimSpace(r.PathValue("action")))
	handle := h.db.Namespace(ns, "")
	var resp any
	decisionReq := client.AcquisitionReviewDecisionRequest{Actor: req.Actor, Note: req.Note}
	switch action {
	case "approve":
		resp, err = handle.ApproveAcquisitionReviewCandidate(r.Context(), candID, decisionReq)
	case "reject":
		resp, err = handle.RejectAcquisitionReviewCandidate(r.Context(), candID, decisionReq)
	default:
		http.Error(w, "action must be approve or reject", http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func (h *adminHandler) handleRecoveryPending(w http.ResponseWriter, r *http.Request) {
	ns := strings.TrimSpace(r.URL.Query().Get("ns"))
	if ns == "" {
		ns = "default"
	}
	ns = h.scopedNamespace(r.Context(), ns)
	pending, err := h.db.Namespace(ns, "").PendingWrites(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"namespace": ns, "pending": pending})
}

func (h *adminHandler) handleRecoveryReconcile(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Namespace string `json:"namespace"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	ns := strings.TrimSpace(req.Namespace)
	if ns == "" {
		ns = strings.TrimSpace(r.URL.Query().Get("ns"))
	}
	if ns == "" {
		ns = "default"
	}
	ns = h.scopedNamespace(r.Context(), ns)
	if err := h.db.Namespace(ns, "").RecoverPendingWrites(r.Context()); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	pending, _ := h.db.Namespace(ns, "").PendingWrites(r.Context())
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"namespace": ns, "reconciled": true, "pending": pending})
}

func (h *adminHandler) handleFeedback(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Namespace string `json:"namespace"`
		NodeID    string `json:"node_id"`
		Action    string `json:"action"`
		Reason    string `json:"reason"`
		Quality   int    `json:"quality"`
	}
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
	handle := h.db.Namespace(ns, "")
	var result client.FeedbackResult
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "validate":
		result, err = handle.ValidateClaim(r.Context(), nodeID)
	case "refute":
		result, err = handle.RefuteClaim(r.Context(), nodeID, req.Reason)
	case "useful":
		q := req.Quality
		if q <= 0 {
			q = 4
		}
		result, err = handle.MarkUseful(r.Context(), nodeID, q)
	case "stale":
		result, err = handle.MarkStale(r.Context(), nodeID, req.Reason)
	default:
		http.Error(w, "action must be validate, refute, useful, or stale", http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}
