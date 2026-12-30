package server

import (
	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/retrieval"
	"github.com/antiartificial/contextdb/pkg/client"
	"time"
)

// ─── Request/Response types ──────────────────────────────────────────────────

type writeRequest struct {
	Mode       string            `json:"mode"`
	Content    string            `json:"content"`
	SourceID   string            `json:"source_id"`
	Labels     []string          `json:"labels"`
	Properties map[string]string `json:"properties"`
	Vector     []float32         `json:"vector"`
	ModelID    string            `json:"model_id"`
	Confidence float64           `json:"confidence"`
	ValidFrom  *time.Time        `json:"valid_from,omitempty"`
	MemType    string            `json:"mem_type,omitempty"`
	Dedup      bool              `json:"dedup,omitempty"`
	SkipDedup  bool              `json:"skip_dedup,omitempty"`
	Provenance *core.Provenance  `json:"provenance,omitempty"`
}

type writeResponse struct {
	NodeID      string   `json:"node_id"`
	Admitted    bool     `json:"admitted"`
	Reason      string   `json:"reason,omitempty"`
	ConflictIDs []string `json:"conflict_ids,omitempty"`
}

type retrieveRequest struct {
	Vector           []float32    `json:"vector"`
	Vectors          [][]float32  `json:"vectors"`
	Text             string       `json:"text"`
	SeedIDs          []string     `json:"seed_ids"`
	TopK             int          `json:"top_k"`
	CandidateK       int          `json:"candidate_k,omitempty"`
	RerankK          int          `json:"rerank_k,omitempty"`
	Labels           []string     `json:"labels"`
	ScoreParams      *scoreParams `json:"score_params,omitempty"`
	AsOf             *time.Time   `json:"as_of,omitempty"`
	ValidAt          *time.Time   `json:"valid_at,omitempty"`
	KnownAt          *time.Time   `json:"known_at,omitempty"`
	IncludeSourceIDs []string     `json:"include_source_ids,omitempty"`
	ExcludeSourceIDs []string     `json:"exclude_source_ids,omitempty"`
	MaxTokens        int          `json:"max_tokens,omitempty"`
}

type retractSourceRequest struct {
	SourceID    string     `json:"source_id"`
	Reason      string     `json:"reason"`
	EffectiveAt *time.Time `json:"effective_at,omitempty"`
}

type scoreParams struct {
	SimilarityWeight float64 `json:"similarity_weight"`
	ConfidenceWeight float64 `json:"confidence_weight"`
	RecencyWeight    float64 `json:"recency_weight"`
	UtilityWeight    float64 `json:"utility_weight"`
	DecayAlpha       float64 `json:"decay_alpha"`
}

type explainRankRequest struct {
	Mode        string       `json:"mode"`
	NodeID      string       `json:"node_id"`
	OtherNodeID string       `json:"other_node_id"`
	Text        string       `json:"text"`
	Vector      []float32    `json:"vector"`
	ScoreParams *scoreParams `json:"score_params,omitempty"`
	AsOf        *time.Time   `json:"as_of,omitempty"`
	MaxDepth    int          `json:"max_depth,omitempty"`
}

type retrieveResponse struct {
	Results        []scoredNodeResponse `json:"results"`
	TokenBudget    int                  `json:"token_budget,omitempty"`
	TokensUsed     int                  `json:"tokens_used,omitempty"`
	CountingMethod string               `json:"counting_method,omitempty"`
	OmittedCount   int                  `json:"omitted_count,omitempty"`
	Truncated      bool                 `json:"truncated,omitempty"`
}

type scoredNodeResponse struct {
	ID              string         `json:"id"`
	Namespace       string         `json:"namespace"`
	Labels          []string       `json:"labels"`
	Properties      map[string]any `json:"properties"`
	Score           float64        `json:"score"`
	SimilarityScore float64        `json:"similarity_score"`
	ConfidenceScore float64        `json:"confidence_score"`
	RecencyScore    float64        `json:"recency_score"`
	UtilityScore    float64        `json:"utility_score"`
	ScoreBreakdown  scoreBreakdown `json:"score_breakdown"`
	RetrievalSource string         `json:"retrieval_source"`
}

type scoreBreakdown struct {
	Similarity float64 `json:"similarity"`
	Confidence float64 `json:"confidence"`
	Recency    float64 `json:"recency"`
	Utility    float64 `json:"utility"`
}

type ingestRequest struct {
	Mode     string `json:"mode"`
	Text     string `json:"text"`
	SourceID string `json:"source_id"`
}

type ingestResponse struct {
	NodesWritten int `json:"nodes_written"`
	EdgesWritten int `json:"edges_written"`
	Rejected     int `json:"rejected"`
}

type consensusResponse struct {
	ClaimID     string  `json:"claim_id"`
	Probability float64 `json:"probability"`
	Confidence  float64 `json:"confidence"`
	SourceCount int     `json:"source_count"`
	Method      string  `json:"method"`
}

type labelSourceRequest struct {
	Mode       string   `json:"mode"`
	ExternalID string   `json:"external_id"`
	Labels     []string `json:"labels"`
}

type feedbackRequest struct {
	Mode    string `json:"mode"`
	Reason  string `json:"reason,omitempty"`
	Quality int    `json:"quality,omitempty"`
}

type reviewDecisionRequest struct {
	Mode      string     `json:"mode"`
	ReviewID  string     `json:"review_id"`
	Status    string     `json:"status"`
	Owner     string     `json:"owner,omitempty"`
	Decision  string     `json:"decision,omitempty"`
	Note      string     `json:"note,omitempty"`
	RecheckAt *time.Time `json:"recheck_at,omitempty"`
}

type reviewEscalationDigestRequest struct {
	Mode                            string   `json:"mode"`
	Note                            string   `json:"note,omitempty"`
	After                           string   `json:"after,omitempty"`
	LowConfidenceThreshold          float64  `json:"low_confidence_threshold,omitempty"`
	SourceTrustThreshold            float64  `json:"source_trust_threshold,omitempty"`
	SourceTrustDropThreshold        float64  `json:"source_trust_drop_threshold,omitempty"`
	SourceRefutationThreshold       int      `json:"source_refutation_threshold,omitempty"`
	EscalationAfterHours            float64  `json:"escalation_after_hours,omitempty"`
	SourceAnomalyEscalationPriority float64  `json:"source_anomaly_escalation_priority,omitempty"`
	Types                           []string `json:"types,omitempty"`
	SourceID                        string   `json:"source_id,omitempty"`
	Status                          string   `json:"status,omitempty"`
	Owner                           string   `json:"owner,omitempty"`
	Limit                           int      `json:"limit,omitempty"`
}

type gapRequest struct {
	Mode       string  `json:"mode"`
	TopK       int     `json:"top_k,omitempty"`
	MinGapSize float64 `json:"min_gap_size,omitempty"`
	MaxGaps    int     `json:"max_gaps,omitempty"`
}

type acquisitionPlanRequest struct {
	Mode       string  `json:"mode"`
	TopK       int     `json:"top_k,omitempty"`
	MinGapSize float64 `json:"min_gap_size,omitempty"`
	MaxGaps    int     `json:"max_gaps,omitempty"`
	Budget     int     `json:"budget,omitempty"`
}

type acquisitionExecuteRequest struct {
	acquisitionPlanRequest
	TaskIDs               []string                      `json:"task_ids,omitempty"`
	Connectors            []client.AcquisitionConnector `json:"connectors,omitempty"`
	AllowedSourceIDs      []string                      `json:"allowed_source_ids,omitempty"`
	MaxResults            int                           `json:"max_results,omitempty"`
	MaxAttempts           int                           `json:"max_attempts,omitempty"`
	Execute               bool                          `json:"execute,omitempty"`
	ReviewBeforeAdmission bool                          `json:"review_before_admission,omitempty"`
}

type acquisitionReceiptsResponse struct {
	Receipts []client.AcquisitionExecutionReceipt `json:"receipts"`
}

type acquisitionRetryCandidatesResponse struct {
	Candidates []client.AcquisitionRetryCandidate `json:"candidates"`
}

type acquisitionRetryRecommendationsResponse struct {
	Recommendations []client.AcquisitionRetryRecommendation `json:"recommendations"`
}

type reviewQueueResponse struct {
	Items []client.ReviewItem `json:"items"`
}

type reviewEscalationDigestResponse struct {
	Digest client.ReviewEscalationDigest `json:"digest"`
}

type reviewEscalationDigestsResponse struct {
	Digests []client.ReviewEscalationDigest `json:"digests"`
}

type reviewHandoffsResponse struct {
	Handoffs []client.ReviewEscalationDigest `json:"handoffs"`
}

type reviewHandoffWebhookPlanRequest struct {
	Mode            string `json:"mode"`
	After           string `json:"after,omitempty"`
	Owner           string `json:"owner,omitempty"`
	EscalationLevel string `json:"escalation_level,omitempty"`
	Limit           int    `json:"limit,omitempty"`
	TargetURL       string `json:"target_url"`
	Secret          string `json:"secret,omitempty"`
	MaxAttempts     int    `json:"max_attempts,omitempty"`
	Execute         bool   `json:"execute,omitempty"`
	TimeoutMS       int    `json:"timeout_ms,omitempty"`
}

type reviewHandoffWebhookRetryRequest struct {
	Mode          string `json:"mode"`
	After         string `json:"after,omitempty"`
	DigestEventID string `json:"digest_event_id"`
	TargetURL     string `json:"target_url"`
	Secret        string `json:"secret,omitempty"`
	MaxAttempts   int    `json:"max_attempts,omitempty"`
	Execute       bool   `json:"execute,omitempty"`
	TimeoutMS     int    `json:"timeout_ms,omitempty"`
}

type reviewHandoffWebhookPlanResponse struct {
	Deliveries []client.ReviewHandoffWebhookDelivery `json:"deliveries"`
}

type reviewHandoffWebhookRetryResponse struct {
	Delivery client.ReviewHandoffWebhookDelivery `json:"delivery"`
}

type reviewHandoffDeliveryReceiptsResponse struct {
	Receipts []client.ReviewHandoffDeliveryReceipt `json:"receipts"`
}

type reviewHandoffRetryCandidatesResponse struct {
	Candidates []client.ReviewHandoffRetryCandidate `json:"candidates"`
}

type reviewHandoffRetryRecommendationsResponse struct {
	Recommendations []client.ReviewHandoffRetryRecommendation `json:"recommendations"`
}

type reviewHandoffRetryFatigueResponse struct {
	Summaries []client.ReviewHandoffRetryFatigueSummary `json:"summaries"`
	Presets   []client.ReviewHandoffRetryFatiguePreset  `json:"presets,omitempty"`
}

type reviewDecisionsResponse struct {
	Decisions []client.ReviewDecision `json:"decisions"`
}

type feedbackResponse struct {
	NodeID            string  `json:"node_id"`
	Action            string  `json:"action"`
	Confidence        float64 `json:"confidence"`
	Utility           float64 `json:"utility"`
	SourceID          string  `json:"source_id,omitempty"`
	SourceCredibility float64 `json:"source_credibility,omitempty"`
	Reason            string  `json:"reason,omitempty"`
}

type narrativeReportResponse struct {
	NodeID                string                      `json:"node_id"`
	Namespace             string                      `json:"namespace"`
	GeneratedAt           time.Time                   `json:"generated_at"`
	Summary               string                      `json:"summary"`
	Claim                 citedClaimResponse          `json:"claim"`
	Evidence              []citedClaimResponse        `json:"evidence"`
	Contradictions        []citedClaimResponse        `json:"contradictions"`
	Provenance            []citedClaimResponse        `json:"provenance"`
	ConfidenceExplanation string                      `json:"confidence_explanation"`
	Grounding             []retrieval.GroundingResult `json:"grounding,omitempty"`
}

type citedClaimResponse struct {
	NodeID          string           `json:"node_id"`
	SourceID        string           `json:"source_id,omitempty"`
	Text            string           `json:"text"`
	Confidence      float64          `json:"confidence"`
	EpistemicType   string           `json:"epistemic_type,omitempty"`
	ValidFrom       time.Time        `json:"valid_from"`
	ValidUntil      *time.Time       `json:"valid_until,omitempty"`
	ProvenanceDepth int              `json:"provenance_depth,omitempty"`
	Relation        string           `json:"relation,omitempty"`
	Provenance      *core.Provenance `json:"provenance,omitempty"`
}

type gapReportResponse struct {
	Namespace     string                 `json:"namespace"`
	Gaps          []knowledgeGapResponse `json:"gaps"`
	CoverageScore float64                `json:"coverage_score"`
	TotalNodes    int                    `json:"total_nodes"`
	GapsDetected  int                    `json:"gaps_detected"`
}

type knowledgeGapResponse struct {
	ID                 string    `json:"id"`
	NearestTopics      []string  `json:"nearest_topics"`
	CentroidVector     []float32 `json:"centroid_vector"`
	DensityScore       float64   `json:"density_score"`
	ConfidenceGap      float64   `json:"confidence_gap"`
	TemporalGapSeconds float64   `json:"temporal_gap_seconds"`
}

// ─── Handlers ────────────────────────────────────────────────────────────────
