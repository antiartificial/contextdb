// Package admin provides a minimal HTML dashboard for contextdb.
//
// Mount the handler at /admin/ to serve the dashboard.
//
//	mux.Handle("/admin/", admin.New(db))
package admin

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"
	"sync"
	"time"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/observe"
	"github.com/antiartificial/contextdb/internal/store"
	"github.com/antiartificial/contextdb/pkg/client"
)

// adminHandler serves the admin dashboard.
type adminHandler struct {
	db              *client.DB
	graph           store.GraphStore
	tenantFn        func(context.Context) string
	mux             *http.ServeMux
	evalMu          sync.Mutex
	evaluations     map[string]store.GraphStore
	evaluationOrder []string
}

//go:embed dist/index.html dist/assets/*
var adminDist embed.FS

// New creates an http.Handler that serves the admin UI at /admin/.
func New(db *client.DB) http.Handler {
	return NewWithTenant(db, nil)
}

// NewWithTenant creates an http.Handler that scopes namespace queries using
// the caller's tenant extracted by tenantFn when present.
func NewWithTenant(db *client.DB, tenantFn func(context.Context) string) http.Handler {
	graph, _, _, _ := db.Stores()
	h := &adminHandler{
		db:          db,
		graph:       graph,
		tenantFn:    tenantFn,
		mux:         http.NewServeMux(),
		evaluations: make(map[string]store.GraphStore),
	}
	staticFS, err := fs.Sub(adminDist, "dist")
	if err == nil {
		h.mux.Handle("GET /admin/assets/", http.StripPrefix("/admin/", http.FileServer(http.FS(staticFS))))
	}

	h.mux.HandleFunc("GET /admin/", h.handleIndex)
	h.mux.HandleFunc("GET /admin/debugger", h.handleIndex)
	h.mux.HandleFunc("GET /admin/api/stats", h.handleStats)
	h.mux.HandleFunc("GET /admin/api/metrics", h.handleMetrics)
	h.mux.HandleFunc("GET /admin/api/ranking-eval", h.handleRankingEval)
	h.mux.HandleFunc("GET /admin/api/belief", h.handleBeliefAudit)
	h.mux.HandleFunc("POST /admin/api/explain-rank", h.handleExplainRank)
	h.mux.HandleFunc("GET /admin/api/search", h.handleSearch)
	h.mux.HandleFunc("GET /admin/api/timetravel", h.handleTimeTravel)
	h.mux.HandleFunc("GET /admin/api/diff", h.handleDiff)
	h.mux.HandleFunc("GET /admin/api/review/queue", h.handleReviewQueue)
	h.mux.HandleFunc("POST /admin/api/review/decisions", h.handleReviewDecision)
	h.mux.HandleFunc("GET /admin/api/acquisition/candidates", h.handleAcquisitionCandidates)
	h.mux.HandleFunc("POST /admin/api/acquisition/candidates/{id}/{action}", h.handleAcquisitionCandidateDecision)
	h.mux.HandleFunc("GET /admin/api/recovery/pending", h.handleRecoveryPending)
	h.mux.HandleFunc("POST /admin/api/recovery/reconcile", h.handleRecoveryReconcile)
	h.mux.HandleFunc("POST /admin/api/feedback", h.handleFeedback)
	h.registerV2Routes()
	h.registerV3Routes()

	return h
}

type adminRankingEvalReport struct {
	EvaluationID     string                     `json:"evaluation_id,omitempty"`
	SchemaVersion    int                        `json:"schema_version"`
	GeneratedAt      string                     `json:"generated_at"`
	ContextDBVersion string                     `json:"contextdb_version"`
	Corpus           string                     `json:"corpus"`
	TopK             int                        `json:"top_k"`
	TotalQueries     int                        `json:"total_queries"`
	PassedQueries    int                        `json:"passed_queries"`
	FailedQueries    int                        `json:"failed_queries"`
	MeanReciprocal   float64                    `json:"mean_reciprocal_rank"`
	Categories       []adminRankingEvalCategory `json:"categories"`
	Queries          []adminRankingEvalQuery    `json:"queries"`
}

type adminRankingEvalCategory struct {
	Category       string  `json:"category"`
	TotalQueries   int     `json:"total_queries"`
	PassedQueries  int     `json:"passed_queries"`
	FailedQueries  int     `json:"failed_queries"`
	PassRate       float64 `json:"pass_rate"`
	MeanReciprocal float64 `json:"mean_reciprocal_rank"`
}

type adminRankingEvalQuery struct {
	ID                 string                   `json:"id"`
	Description        string                   `json:"description"`
	Namespace          string                   `json:"namespace"`
	Category           string                   `json:"category"`
	ExpectedRankCutoff int                      `json:"expected_rank_cutoff"`
	CorrectRank        int                      `json:"correct_rank,omitempty"`
	ReciprocalRank     float64                  `json:"reciprocal_rank"`
	Passed             bool                     `json:"passed"`
	TopResults         []adminRankingEvalResult `json:"top_results"`
}

type adminRankingEvalResult struct {
	Rank            int                 `json:"rank"`
	NodeID          string              `json:"node_id"`
	Text            string              `json:"text,omitempty"`
	Expected        bool                `json:"expected"`
	Score           float64             `json:"score"`
	SimilarityScore float64             `json:"similarity_score"`
	ConfidenceScore float64             `json:"confidence_score"`
	RecencyScore    float64             `json:"recency_score"`
	UtilityScore    float64             `json:"utility_score"`
	ScoreBreakdown  core.ScoreBreakdown `json:"score_breakdown"`
	RetrievalSource string              `json:"retrieval_source,omitempty"`
}

type adminBeliefAuditResponse struct {
	Node              core.Node                 `json:"Node"`
	Source            *core.Source              `json:"Source"`
	Supporters        []observe.EvidenceNode    `json:"Supporters"`
	Contradictors     []observe.EvidenceNode    `json:"Contradictors"`
	ProvenanceChain   []observe.EvidenceNode    `json:"ProvenanceChain"`
	ConfidenceHistory []observe.ConfidencePoint `json:"ConfidenceHistory"`
	AuditedAt         time.Time                 `json:"AuditedAt"`
	Epistemics        adminEpistemicsSummary    `json:"epistemics"`
}

type adminEpistemicsSummary struct {
	NodeID              string                         `json:"node_id"`
	Namespace           string                         `json:"namespace"`
	Text                string                         `json:"text,omitempty"`
	Labels              []string                       `json:"labels,omitempty"`
	Source              adminSourceContext             `json:"source"`
	ConfidenceTimeline  []adminConfidenceTimelinePoint `json:"confidence_timeline"`
	SourceTrustTimeline []adminSourceTrustPoint        `json:"source_trust_timeline"`
	ContradictionPaths  []adminContradictionPath       `json:"contradiction_paths"`
	GraphContext        []adminGraphContextNode        `json:"graph_context"`
	Counts              adminEpistemicsCounts          `json:"counts"`
}

type adminSourceContext struct {
	ID                   string   `json:"id,omitempty"`
	ExternalID           string   `json:"external_id,omitempty"`
	Labels               []string `json:"labels,omitempty"`
	EffectiveCredibility float64  `json:"effective_credibility"`
	CredibilityVariance  float64  `json:"credibility_variance"`
	Alpha                float64  `json:"alpha,omitempty"`
	Beta                 float64  `json:"beta,omitempty"`
	ClaimsAsserted       int64    `json:"claims_asserted,omitempty"`
	ClaimsValidated      int64    `json:"claims_validated,omitempty"`
	ClaimsRefuted        int64    `json:"claims_refuted,omitempty"`
	UpdatedAt            string   `json:"updated_at,omitempty"`
}

type adminConfidenceTimelinePoint struct {
	Time       string  `json:"time"`
	Confidence float64 `json:"confidence"`
	Version    uint64  `json:"version"`
}

type adminSourceTrustPoint struct {
	Time              string  `json:"time"`
	SourceID          string  `json:"source_id"`
	NodeID            string  `json:"node_id"`
	Action            string  `json:"action"`
	SourceCredibility float64 `json:"source_credibility"`
	Reason            string  `json:"reason,omitempty"`
}

type adminContradictionPath struct {
	Direction     string  `json:"direction"`
	Relation      string  `json:"relation"`
	ClaimID       string  `json:"claim_id"`
	ClaimText     string  `json:"claim_text,omitempty"`
	OtherNodeID   string  `json:"other_node_id"`
	OtherText     string  `json:"other_text,omitempty"`
	OtherSourceID string  `json:"other_source_id,omitempty"`
	EdgeID        string  `json:"edge_id"`
	EdgeWeight    float64 `json:"edge_weight"`
	Severity      string  `json:"severity"`
	ConfidenceGap float64 `json:"confidence_gap"`
}

type adminGraphContextNode struct {
	NodeID     string   `json:"node_id"`
	Text       string   `json:"text,omitempty"`
	SourceID   string   `json:"source_id,omitempty"`
	Labels     []string `json:"labels,omitempty"`
	Relation   string   `json:"relation"`
	Direction  string   `json:"direction"`
	EdgeType   string   `json:"edge_type"`
	EdgeWeight float64  `json:"edge_weight"`
	Confidence float64  `json:"confidence"`
	ValidFrom  string   `json:"valid_from,omitempty"`
}

type adminEpistemicsCounts struct {
	Supporters         int `json:"supporters"`
	Contradictors      int `json:"contradictors"`
	Provenance         int `json:"provenance"`
	GraphNeighbors     int `json:"graph_neighbors"`
	SourceTrustPoints  int `json:"source_trust_points"`
	ConfidenceVersions int `json:"confidence_versions"`
}

func (h *adminHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

// parseTime parses an RFC3339 or YYYY-MM-DD formatted time string.
func parseTime(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t, err = time.Parse("2006-01-02", s)
	}
	return t, err
}

// handleIndex serves the main dashboard HTML page.
func (h *adminHandler) handleIndex(w http.ResponseWriter, r *http.Request) {
	index, err := adminDist.ReadFile("dist/index.html")
	if err != nil {
		http.Error(w, "admin UI is not built; run npm run admin:build", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(index)
}

// handleStats returns JSON stats for the dashboard.
func (h *adminHandler) handleStats(w http.ResponseWriter, r *http.Request) {
	stats := h.db.Stats()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(stats)
}

type adminMetricsSnapshot struct {
	Mode        string                `json:"mode"`
	GeneratedAt string                `json:"generated_at"`
	Health      adminMetricsHealth    `json:"health"`
	Ingest      adminIngestMetrics    `json:"ingest"`
	Retrieval   adminRetrievalMetrics `json:"retrieval"`
	Latency     adminLatencyMetrics   `json:"latency"`
}

type adminMetricsHealth struct {
	Status  string   `json:"status"`
	Signals []string `json:"signals"`
}

type adminIngestMetrics struct {
	Total         int64   `json:"total"`
	Admitted      int64   `json:"admitted"`
	Rejected      int64   `json:"rejected"`
	AdmissionRate float64 `json:"admission_rate"`
	RejectionRate float64 `json:"rejection_rate"`
}

type adminRetrievalMetrics struct {
	Total     int64   `json:"total"`
	Errors    int64   `json:"errors"`
	ErrorRate float64 `json:"error_rate"`
}

type adminLatencyMetrics struct {
	P50Us  float64 `json:"p50_us"`
	P95Us  float64 `json:"p95_us"`
	MeanUs float64 `json:"mean_us"`
	P50Ms  float64 `json:"p50_ms"`
	P95Ms  float64 `json:"p95_ms"`
	MeanMs float64 `json:"mean_ms"`
}

func (h *adminHandler) handleMetrics(w http.ResponseWriter, r *http.Request) {
	metrics := buildAdminMetricsSnapshot(h.db.Stats(), time.Now().UTC())
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(metrics)
}

func buildAdminMetricsSnapshot(stats client.DBStats, generatedAt time.Time) adminMetricsSnapshot {
	ingestTotal := float64(stats.IngestTotal)
	retrievalTotal := float64(stats.RetrievalTotal)
	admissionRate := ratio(float64(stats.IngestAdmitted), ingestTotal)
	rejectionRate := ratio(float64(stats.IngestRejected), ingestTotal)
	errorRate := ratio(float64(stats.RetrievalErrors), retrievalTotal)
	status := "healthy"
	signals := []string{"admin metrics online"}
	if stats.RetrievalErrors > 0 {
		status = "degraded"
		signals = append(signals, "retrieval errors observed")
	}
	if stats.IngestRejected > 0 {
		if status == "healthy" {
			status = "watch"
		}
		signals = append(signals, "ingest rejections observed")
	}
	if stats.IngestTotal == 0 && stats.RetrievalTotal == 0 {
		signals = append(signals, "no traffic recorded yet")
	}
	return adminMetricsSnapshot{
		Mode:        string(stats.Mode),
		GeneratedAt: generatedAt.Format(time.RFC3339),
		Health: adminMetricsHealth{
			Status:  status,
			Signals: signals,
		},
		Ingest: adminIngestMetrics{
			Total:         stats.IngestTotal,
			Admitted:      stats.IngestAdmitted,
			Rejected:      stats.IngestRejected,
			AdmissionRate: admissionRate,
			RejectionRate: rejectionRate,
		},
		Retrieval: adminRetrievalMetrics{
			Total:     stats.RetrievalTotal,
			Errors:    stats.RetrievalErrors,
			ErrorRate: errorRate,
		},
		Latency: adminLatencyMetrics{
			P50Us:  stats.LatencyP50Us,
			P95Us:  stats.LatencyP95Us,
			MeanUs: stats.LatencyMeanUs,
			P50Ms:  stats.LatencyP50Us / 1000,
			P95Ms:  stats.LatencyP95Us / 1000,
			MeanMs: stats.LatencyMeanUs / 1000,
		},
	}
}

func ratio(numerator, denominator float64) float64 {
	if denominator <= 0 {
		return 0
	}
	return numerator / denominator
}

type adminExplainRankRequest struct {
	Namespace   string    `json:"namespace"`
	NodeID      string    `json:"node_id"`
	OtherNodeID string    `json:"other_node_id"`
	Text        string    `json:"text,omitempty"`
	Vector      []float32 `json:"vector,omitempty"`
	MaxDepth    int       `json:"max_depth,omitempty"`
}

func (h *adminHandler) scopedNamespace(ctx context.Context, ns string) string {
	if h.tenantFn != nil {
		if tenant := h.tenantFn(ctx); tenant != "" {
			return tenant + "/" + ns
		}
	}
	return ns
}

