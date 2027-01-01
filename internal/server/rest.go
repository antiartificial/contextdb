package server

import (
	"encoding/json"
	"fmt"
	"github.com/antiartificial/contextdb/internal/buildinfo"
	"github.com/antiartificial/contextdb/internal/compact"
	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/internal/retrieval"
	"github.com/antiartificial/contextdb/internal/store/postgres"
	"github.com/antiartificial/contextdb/pkg/client"
	"net/http"
	"strings"
	"sync"
	"time"
)

type RESTServer struct {
	db             *client.DB
	broker         EventBus
	quotas         *TenantQuotaManager
	gdprMu         sync.Mutex
	gdprSigningKey string
	gdprKeys       *compact.GDPRKeyStore
}

// NewRESTServer returns a REST server backed by the given DB.
func NewRESTServer(db *client.DB) *RESTServer {
	_, _, kv, _ := db.Stores()
	return &RESTServer{
		db:     db,
		broker: NewEventBroker(),
		quotas: NewTenantQuotaManager(kv),
	}
}

// WithEventBus attaches a custom or distributed EventBus for live event fan-out.
func (s *RESTServer) WithEventBus(bus EventBus) *RESTServer {
	if bus != nil {
		s.broker = bus
	}
	return s
}

// Handler returns an http.Handler with all REST routes.
func (s *RESTServer) Handler() http.Handler {
	mux := http.NewServeMux()

	// POST /v1/namespaces/{ns}/write
	mux.HandleFunc("POST /v1/namespaces/{ns}/write", s.handleWrite)

	// POST /v1/namespaces/{ns}/retrieve
	mux.HandleFunc("POST /v1/namespaces/{ns}/retrieve", s.handleRetrieve)
	mux.HandleFunc("POST /v1/namespaces/{ns}/query", s.handleDSLQuery)
	mux.HandleFunc("POST /v1/namespaces/{ns}/rank/explain", s.handleExplainRank)
	mux.HandleFunc("GET /v1/namespaces/{ns}/belief-diff", s.handleBeliefDiff)
	mux.HandleFunc("POST /v1/namespaces/{ns}/gdpr/erase", s.handleGDPRErase)

	// POST /v1/namespaces/{ns}/ingest
	mux.HandleFunc("POST /v1/namespaces/{ns}/ingest", s.handleIngest)

	// GET /v1/namespaces/{ns}/nodes/{id}
	mux.HandleFunc("GET /v1/namespaces/{ns}/nodes/{id}", s.handleGetNode)

	// POST /v1/namespaces/{ns}/sources/label
	mux.HandleFunc("POST /v1/namespaces/{ns}/sources/label", s.handleLabelSource)
	mux.HandleFunc("GET /v1/namespaces/{ns}/sources/{sourceID}/trust", s.handleSourceTrustTimeline)
	mux.HandleFunc("GET /v1/namespaces/{ns}/review/queue", s.handleReviewQueue)
	mux.HandleFunc("GET /v1/namespaces/{ns}/review/escalations", s.handleReviewEscalations)
	mux.HandleFunc("GET /v1/namespaces/{ns}/review/handoffs", s.handleReviewHandoffs)
	mux.HandleFunc("POST /v1/namespaces/{ns}/review/handoff-webhooks/plan", s.handleReviewHandoffWebhookPlan)
	mux.HandleFunc("POST /v1/namespaces/{ns}/review/handoff-webhooks/deliver", s.handleReviewHandoffWebhookDeliver)
	mux.HandleFunc("POST /v1/namespaces/{ns}/review/handoff-webhooks/retry", s.handleReviewHandoffWebhookRetry)
	mux.HandleFunc("GET /v1/namespaces/{ns}/review/handoff-webhooks/receipts", s.handleReviewHandoffWebhookReceipts)
	mux.HandleFunc("GET /v1/namespaces/{ns}/review/handoff-webhooks/retry-candidates", s.handleReviewHandoffWebhookRetryCandidates)
	mux.HandleFunc("GET /v1/namespaces/{ns}/review/handoff-webhooks/retry-recommendations", s.handleReviewHandoffWebhookRetryRecommendations)
	mux.HandleFunc("GET /v1/namespaces/{ns}/review/handoff-webhooks/retry-fatigue", s.handleReviewHandoffWebhookRetryFatigue)
	mux.HandleFunc("GET /v1/namespaces/{ns}/review/escalation-digests", s.handleReviewEscalationDigests)
	mux.HandleFunc("POST /v1/namespaces/{ns}/review/escalation-digests", s.handleRecordReviewEscalationDigest)
	mux.HandleFunc("GET /v1/namespaces/{ns}/review/decisions", s.handleReviewDecisions)
	mux.HandleFunc("POST /v1/namespaces/{ns}/review/decisions", s.handleRecordReviewDecision)

	s.registerReviewWorkerRoutes(mux)

	// POST /v1/namespaces/{ns}/consensus/{claimID}
	mux.HandleFunc("POST /v1/namespaces/{ns}/consensus/{claimID}", s.handleConsensus)

	mux.HandleFunc("POST /v1/namespaces/{ns}/nodes/{id}/validate", s.handleValidateClaim)
	mux.HandleFunc("POST /v1/namespaces/{ns}/nodes/{id}/refute", s.handleRefuteClaim)
	mux.HandleFunc("POST /v1/namespaces/{ns}/nodes/{id}/useful", s.handleMarkUseful)
	mux.HandleFunc("POST /v1/namespaces/{ns}/nodes/{id}/stale", s.handleMarkStale)
	mux.HandleFunc("POST /v1/namespaces/{ns}/nodes/{id}/retract", s.handleRetractNode)
	mux.HandleFunc("POST /v1/namespaces/{ns}/nodes/{id}/retract-source", s.handleRetractSourceAssertion)
	mux.HandleFunc("GET /v1/namespaces/{ns}/feedback/events", s.handleFeedbackEvents)
	mux.HandleFunc("GET /v1/namespaces/{ns}/events/stream", s.handleEventStream)

	mux.HandleFunc("GET /v1/namespaces/{ns}/nodes/{id}/narrative", s.handleNarrative)
	mux.HandleFunc("POST /v1/namespaces/{ns}/gaps", s.handleKnowledgeGaps)
	mux.HandleFunc("POST /v1/namespaces/{ns}/acquisition/plan", s.handleAcquisitionPlan)
	mux.HandleFunc("POST /v1/namespaces/{ns}/acquisition/execute", s.handleAcquisitionExecute)
	mux.HandleFunc("GET /v1/namespaces/{ns}/acquisition/receipts", s.handleAcquisitionReceipts)
	mux.HandleFunc("GET /v1/namespaces/{ns}/acquisition/retry-candidates", s.handleAcquisitionRetryCandidates)
	mux.HandleFunc("GET /v1/namespaces/{ns}/acquisition/retry-recommendations", s.handleAcquisitionRetryRecommendations)

	s.registerAcquisitionReviewRoutes(mux)
	s.registerRecoveryRoutes(mux)
	s.registerBranchRoutes(mux)
	s.registerViewRoutes(mux)
	s.registerCognitiveRoutes(mux)
	s.registerAPIKeyRoutes(mux)
	s.registerQuotaRoutes(mux)
	s.registerComplianceRoutes(mux)
	mux.HandleFunc("GET /v1/namespaces/{ns}/audit/verify", s.handleAuditVerify)
	mux.HandleFunc("GET /v1/namespaces/{ns}/calibration", s.handleGetCalibration)
	mux.HandleFunc("POST /v1/namespaces/{ns}/calibration/fit", s.handleFitCalibration)

	// GET /v1/stats
	mux.HandleFunc("GET /v1/stats", s.handleStats)
	mux.HandleFunc("GET /v1/backends", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.db.Backends())
	})

	// GET /v1/ping
	mux.HandleFunc("GET /v1/ping", s.handlePing)

	mux.HandleFunc("GET /v1/version", s.handleVersion)
	mux.HandleFunc("GET /v1/features", s.handleFeatures)
	mux.HandleFunc("GET /v1/migrations", s.handleMigrations)

	if gql, err := NewGraphQLServer(s.db); err == nil {
		mux.Handle("GET /graphql", gql)
		mux.Handle("POST /graphql", gql)
	}

	return s.quotas.Middleware(mux)
}

func (s *RESTServer) handleStats(w http.ResponseWriter, r *http.Request) {
	stats := s.db.Stats()
	writeJSON(w, http.StatusOK, stats)
}

func parseQueryTime(w http.ResponseWriter, r *http.Request, key string) (time.Time, bool) {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return time.Time{}, true
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid %s timestamp: %w", key, err))
		return time.Time{}, false
	}
	return parsed, true
}

func (s *RESTServer) handlePing(w http.ResponseWriter, r *http.Request) {
	if err := s.db.Ping(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *RESTServer) handleVersion(w http.ResponseWriter, r *http.Request) {
	info := buildinfo.Current(postgres.AvailableMigrations())
	writeJSON(w, http.StatusOK, info)
}

func (s *RESTServer) handleFeatures(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"version":  buildinfo.Version,
		"features": buildinfo.Features(),
	})
}

func (s *RESTServer) handleMigrations(w http.ResponseWriter, r *http.Request) {
	migrations := postgres.AvailableMigrations()
	info := buildinfo.Current(migrations)
	writeJSON(w, http.StatusOK, map[string]any{
		"version":          buildinfo.Version,
		"latest_migration": info.LatestMigration,
		"migrations":       migrations,
	})
}

// ─── Helpers ─────────────────────────────────────────────────────────────────

func resolveMode(mode string) namespace.Mode {
	switch strings.ToLower(mode) {
	case "belief_system":
		return namespace.ModeBeliefSystem
	case "agent_memory":
		return namespace.ModeAgentMemory
	case "procedural":
		return namespace.ModeProcedural
	default:
		return namespace.ModeGeneral
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func newScoredNodeResponse(r client.Result) scoredNodeResponse {
	return scoredNodeResponse{
		ID:              r.Node.ID.String(),
		Namespace:       r.Node.Namespace,
		Labels:          r.Node.Labels,
		Properties:      r.Node.Properties,
		Score:           r.Score,
		SimilarityScore: r.SimilarityScore,
		ConfidenceScore: r.ConfidenceScore,
		RecencyScore:    r.RecencyScore,
		UtilityScore:    r.UtilityScore,
		ScoreBreakdown: scoreBreakdown{
			Similarity: r.Breakdown.Similarity,
			Confidence: r.Breakdown.Confidence,
			Recency:    r.Breakdown.Recency,
			Utility:    r.Breakdown.Utility,
		},
		RetrievalSource: r.RetrievalSource,
	}
}

func newFeedbackResponse(r client.FeedbackResult) feedbackResponse {
	return feedbackResponse{
		NodeID:            r.NodeID.String(),
		Action:            r.Action,
		Confidence:        r.Confidence,
		Utility:           r.Utility,
		SourceID:          r.SourceID,
		SourceCredibility: r.SourceCredibility,
		Reason:            r.Reason,
	}
}

func newNarrativeReportResponse(r *retrieval.NarrativeReport) narrativeReportResponse {
	return narrativeReportResponse{
		NodeID:                r.NodeID.String(),
		Namespace:             r.Namespace,
		GeneratedAt:           r.GeneratedAt,
		Summary:               r.Summary,
		Claim:                 newCitedClaimResponse(r.Claim),
		Evidence:              newCitedClaimResponses(r.Evidence),
		Contradictions:        newCitedClaimResponses(r.Contradictions),
		Provenance:            newCitedClaimResponses(r.Provenance),
		ConfidenceExplanation: r.ConfidenceExplanation,
		Grounding:             r.Grounding,
	}
}

func newCitedClaimResponses(claims []retrieval.CitedClaim) []citedClaimResponse {
	out := make([]citedClaimResponse, len(claims))
	for i, claim := range claims {
		out[i] = newCitedClaimResponse(claim)
	}
	return out
}

func newCitedClaimResponse(c retrieval.CitedClaim) citedClaimResponse {
	return citedClaimResponse{
		NodeID:          c.NodeID.String(),
		SourceID:        c.SourceID,
		Text:            c.Text,
		Confidence:      c.Confidence,
		EpistemicType:   c.EpistemicType,
		ValidFrom:       c.ValidFrom,
		ValidUntil:      c.ValidUntil,
		ProvenanceDepth: c.ProvenanceDepth,
		Relation:        c.Relation,
		Provenance:      c.Provenance,
	}
}

func newGapReportResponse(r *retrieval.GapReport) gapReportResponse {
	out := gapReportResponse{
		Namespace:     r.Namespace,
		CoverageScore: r.CoverageScore,
		TotalNodes:    r.TotalNodes,
		GapsDetected:  r.GapsDetected,
		Gaps:          make([]knowledgeGapResponse, len(r.Gaps)),
	}
	for i, gap := range r.Gaps {
		out.Gaps[i] = knowledgeGapResponse{
			ID:                 gap.ID.String(),
			NearestTopics:      gap.NearestTopics,
			CentroidVector:     gap.CentroidVector,
			DensityScore:       gap.DensityScore,
			ConfidenceGap:      gap.ConfidenceGap,
			TemporalGapSeconds: gap.TemporalGap.Seconds(),
		}
	}
	return out
}
