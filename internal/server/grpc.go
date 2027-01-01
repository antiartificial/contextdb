package server

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/internal/store"
	"github.com/antiartificial/contextdb/pkg/client"
	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"time"
)

type contextDBService interface{}

// GRPCService implements the contextdb gRPC service.
// Since we don't rely on protoc-generated code, this uses a manual
// service registration approach with JSON-encoded messages over gRPC.
type GRPCService struct {
	db     *client.DB
	graph  store.GraphStore
	vecs   store.VectorIndex
	kv     store.KVStore
	log    store.EventLog
	broker EventBus
}

// NewGRPCService returns a gRPC service backed by the given DB.
func NewGRPCService(db *client.DB) *GRPCService {
	graph, vecs, kv, log := db.Stores()
	return &GRPCService{db: db, graph: graph, vecs: vecs, kv: kv, log: log, broker: NewEventBroker()}
}

// WithEventBus attaches a shared or distributed EventBus for WatchEvents streams.
func (s *GRPCService) WithEventBus(bus EventBus) *GRPCService {
	if bus != nil {
		s.broker = bus
	}
	return s
}

// Register registers all RPC methods with the gRPC server.
func (s *GRPCService) Register(srv *grpc.Server) {
	// Register service descriptor for reflection.
	// Since we don't have generated code, we use unary handlers directly.
	desc := grpc.ServiceDesc{
		ServiceName: "contextdb.v1.ContextDB",
		HandlerType: (*contextDBService)(nil),
		Methods: []grpc.MethodDesc{
			{MethodName: "Write", Handler: s.handleWrite},
			{MethodName: "Retrieve", Handler: s.handleRetrieve},
			{MethodName: "IngestText", Handler: s.handleIngestText},
			{MethodName: "LabelSource", Handler: s.handleLabelSource},
			{MethodName: "ValidateClaim", Handler: s.handleValidateClaim},
			{MethodName: "RefuteClaim", Handler: s.handleRefuteClaim},
			{MethodName: "MarkUseful", Handler: s.handleMarkUseful},
			{MethodName: "MarkStale", Handler: s.handleMarkStale},
			{MethodName: "Ping", Handler: s.handlePing},
			// Low-level store methods for ModeRemote
			{MethodName: "GetNode", Handler: s.handleGetNode},
			{MethodName: "GetNodeByFingerprint", Handler: s.handleGetNodeByFingerprint},
			{MethodName: "TouchNode", Handler: s.handleTouchNode},
			{MethodName: "UpsertNode", Handler: s.handleUpsertNode},
			{MethodName: "UpsertNodeIfVersion", Handler: s.handleUpsertNodeIfVersion},
			{MethodName: "UpsertNodeAndEdgeIfVersion", Handler: s.handleUpsertNodeAndEdgeIfVersion},
			{MethodName: "NodeHistory", Handler: s.handleNodeHistory},
			{MethodName: "RetractNode", Handler: s.handleRetractNode},
			{MethodName: "SearchText", Handler: s.handleSearchText},
			{MethodName: "ValidAt", Handler: s.handleValidAt},
			{MethodName: "Diff", Handler: s.handleDiff},
			{MethodName: "UpsertEdge", Handler: s.handleUpsertEdge},
			{MethodName: "InvalidateEdge", Handler: s.handleInvalidateEdge},
			{MethodName: "Edges", Handler: s.handleEdges},
			{MethodName: "WalkGraph", Handler: s.handleWalkGraph},
			{MethodName: "ManageSource", Handler: s.handleManageSource},
			{MethodName: "VectorIndex", Handler: s.handleVectorIndex},
			{MethodName: "VectorSearch", Handler: s.handleVectorSearch},
			{MethodName: "KV", Handler: s.handleKV},
			{MethodName: "EventAppend", Handler: s.handleEventAppend},
			{MethodName: "EventSince", Handler: s.handleEventSince},
			{MethodName: "EventSinceAll", Handler: s.handleEventSinceAll},
			{MethodName: "EventMarkProcessed", Handler: s.handleEventMarkProcessed},
		},
		Streams: []grpc.StreamDesc{
			{
				StreamName:    "StreamRetrieve",
				Handler:       s.handleStreamRetrieve,
				ServerStreams: true,
				ClientStreams: false,
			},
			{
				StreamName:    "WatchEvents",
				Handler:       s.handleWatchEvents,
				ServerStreams: true,
				ClientStreams: false,
			},
		},
	}
	// Hand-written handlers decode their request themselves, so wrap dispatch
	// here to ensure server interceptors still run before any handler work.
	for i := range desc.Methods {
		method := desc.Methods[i].MethodName
		handler := desc.Methods[i].Handler
		desc.Methods[i].Handler = func(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
			if interceptor == nil {
				return handler(srv, ctx, dec, nil)
			}
			return interceptor(ctx, nil, &grpc.UnaryServerInfo{Server: srv, FullMethod: "/contextdb.v1.ContextDB/" + method}, func(ctx context.Context, _ interface{}) (interface{}, error) {
				return handler(srv, ctx, dec, nil)
			})
		}
	}
	srv.RegisterService(&desc, s)
}

// ─── gRPC message types ──────────────────────────────────────────────────────

// GRPCWriteRequest is the gRPC-friendly write request.
type GRPCWriteRequest struct {
	Namespace     string            `json:"namespace"`
	NamespaceMode string            `json:"namespace_mode"`
	Content       string            `json:"content"`
	SourceID      string            `json:"source_id"`
	Labels        []string          `json:"labels"`
	Properties    map[string]string `json:"properties"`
	Vector        []float32         `json:"vector"`
	ModelID       string            `json:"model_id"`
	Confidence    float64           `json:"confidence"`
	ValidFrom     *time.Time        `json:"valid_from,omitempty"`
	Dedup         bool              `json:"dedup,omitempty"`
	SkipDedup     bool              `json:"skip_dedup,omitempty"`
}

// GRPCWriteResponse is the gRPC write response.
type GRPCWriteResponse struct {
	NodeID      string   `json:"node_id"`
	Admitted    bool     `json:"admitted"`
	Reason      string   `json:"reason,omitempty"`
	ConflictIDs []string `json:"conflict_ids,omitempty"`
}

// GRPCRetrieveRequest is the gRPC retrieve request.
type GRPCRetrieveRequest struct {
	Namespace        string       `json:"namespace"`
	Vector           []float32    `json:"vector"`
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
}

// GRPCRetrieveResponse is the gRPC retrieve response.
type GRPCRetrieveResponse struct {
	Results []scoredNodeResponse `json:"results"`
}

// GRPCIngestRequest is the gRPC ingest text request.
type GRPCIngestRequest struct {
	Namespace     string `json:"namespace"`
	NamespaceMode string `json:"namespace_mode"`
	Text          string `json:"text"`
	SourceID      string `json:"source_id"`
}

// GRPCIngestResponse is the gRPC ingest response.
type GRPCIngestResponse struct {
	NodesWritten int `json:"nodes_written"`
	EdgesWritten int `json:"edges_written"`
	Rejected     int `json:"rejected"`
}

// GRPCLabelSourceRequest is the gRPC label source request.
type GRPCLabelSourceRequest struct {
	Namespace     string   `json:"namespace"`
	NamespaceMode string   `json:"namespace_mode"`
	ExternalID    string   `json:"external_id"`
	Labels        []string `json:"labels"`
}

type GRPCFeedbackRequest struct {
	Namespace     string `json:"namespace"`
	NamespaceMode string `json:"namespace_mode"`
	NodeID        string `json:"node_id"`
	Reason        string `json:"reason,omitempty"`
	Quality       int    `json:"quality,omitempty"`
}

type GRPCFeedbackResponse struct {
	NodeID            string  `json:"node_id"`
	Action            string  `json:"action"`
	Confidence        float64 `json:"confidence"`
	Utility           float64 `json:"utility"`
	SourceID          string  `json:"source_id,omitempty"`
	SourceCredibility float64 `json:"source_credibility,omitempty"`
	Reason            string  `json:"reason,omitempty"`
}

// ─── Handlers ────────────────────────────────────────────────────────────────

func (s *GRPCService) handleWrite(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req GRPCWriteRequest
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	tenant := TenantFromContext(ctx)
	ns := req.Namespace
	if tenant != "" {
		ns = tenant + "/" + ns
	}

	mode := resolveMode(req.NamespaceMode)
	h := s.db.Namespace(ns, mode)

	props := make(map[string]any)
	for k, v := range req.Properties {
		props[k] = v
	}

	var validFrom time.Time
	if req.ValidFrom != nil {
		validFrom = *req.ValidFrom
	}

	result, err := h.Write(ctx, client.WriteRequest{
		Content:    req.Content,
		SourceID:   req.SourceID,
		Labels:     req.Labels,
		Properties: props,
		Vector:     req.Vector,
		ModelID:    req.ModelID,
		Confidence: req.Confidence,
		ValidFrom:  validFrom,
		Dedup:      req.Dedup,
		SkipDedup:  req.SkipDedup,
	})
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	conflictIDs := make([]string, len(result.ConflictIDs))
	for i, id := range result.ConflictIDs {
		conflictIDs[i] = id.String()
	}

	return &GRPCWriteResponse{
		NodeID:      result.NodeID.String(),
		Admitted:    result.Admitted,
		Reason:      result.Reason,
		ConflictIDs: conflictIDs,
	}, nil
}

func (s *GRPCService) handleRetrieve(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req GRPCRetrieveRequest
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	tenant := TenantFromContext(ctx)
	ns := req.Namespace
	if tenant != "" {
		ns = tenant + "/" + ns
	}

	h := s.db.Namespace(ns, namespace.ModeGeneral)

	var seedIDs []uuid.UUID
	for _, s := range req.SeedIDs {
		id, err := uuid.Parse(s)
		if err != nil {
			continue
		}
		seedIDs = append(seedIDs, id)
	}

	var sp core.ScoreParams
	if req.ScoreParams != nil {
		sp = core.ScoreParams{
			SimilarityWeight: req.ScoreParams.SimilarityWeight,
			ConfidenceWeight: req.ScoreParams.ConfidenceWeight,
			RecencyWeight:    req.ScoreParams.RecencyWeight,
			UtilityWeight:    req.ScoreParams.UtilityWeight,
			DecayAlpha:       req.ScoreParams.DecayAlpha,
		}
	}

	var asOf time.Time
	if req.AsOf != nil {
		asOf = *req.AsOf
	}
	var validAt, knownAt time.Time
	if req.ValidAt != nil {
		validAt = *req.ValidAt
	}
	if req.KnownAt != nil {
		knownAt = *req.KnownAt
	}

	results, err := h.Retrieve(ctx, client.RetrieveRequest{
		Vector:           req.Vector,
		Text:             req.Text,
		SeedIDs:          seedIDs,
		TopK:             req.TopK,
		CandidateK:       req.CandidateK,
		RerankK:          req.RerankK,
		Labels:           req.Labels,
		ScoreParams:      sp,
		AsOf:             asOf,
		ValidAt:          validAt,
		KnownAt:          knownAt,
		IncludeSourceIDs: req.IncludeSourceIDs,
		ExcludeSourceIDs: req.ExcludeSourceIDs,
	})
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	resp := &GRPCRetrieveResponse{Results: make([]scoredNodeResponse, len(results))}
	for i, r := range results {
		resp.Results[i] = newScoredNodeResponse(r)
	}

	return resp, nil
}

func (s *GRPCService) handleIngestText(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req GRPCIngestRequest
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	tenant := TenantFromContext(ctx)
	ns := req.Namespace
	if tenant != "" {
		ns = tenant + "/" + ns
	}

	mode := resolveMode(req.NamespaceMode)
	h := s.db.Namespace(ns, mode)

	result, err := h.IngestText(ctx, req.Text, req.SourceID)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	return &GRPCIngestResponse{
		NodesWritten: result.NodesWritten,
		EdgesWritten: result.EdgesWritten,
		Rejected:     result.Rejected,
	}, nil
}

func (s *GRPCService) handleLabelSource(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req GRPCLabelSourceRequest
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	tenant := TenantFromContext(ctx)
	ns := req.Namespace
	if tenant != "" {
		ns = tenant + "/" + ns
	}

	mode := resolveMode(req.NamespaceMode)
	h := s.db.Namespace(ns, mode)

	if err := h.LabelSource(ctx, req.ExternalID, req.Labels); err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	return &struct{}{}, nil
}

func (s *GRPCService) handleValidateClaim(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	return s.handleFeedback(ctx, dec, "validate")
}

func (s *GRPCService) handleRefuteClaim(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	return s.handleFeedback(ctx, dec, "refute")
}

func (s *GRPCService) handleMarkUseful(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	return s.handleFeedback(ctx, dec, "useful")
}

func (s *GRPCService) handleMarkStale(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	return s.handleFeedback(ctx, dec, "stale")
}

func (s *GRPCService) handleFeedback(ctx context.Context, dec func(interface{}) error, action string) (interface{}, error) {
	var req GRPCFeedbackRequest
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	tenant := TenantFromContext(ctx)
	ns := req.Namespace
	if tenant != "" {
		ns = tenant + "/" + ns
	}
	nodeID, err := uuid.Parse(req.NodeID)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid node_id: "+err.Error())
	}

	h := s.db.Namespace(ns, resolveMode(req.NamespaceMode))
	var result client.FeedbackResult
	switch action {
	case "validate":
		result, err = h.ValidateClaim(ctx, nodeID)
	case "refute":
		result, err = h.RefuteClaim(ctx, nodeID, req.Reason)
	case "useful":
		result, err = h.MarkUseful(ctx, nodeID, req.Quality)
	case "stale":
		result, err = h.MarkStale(ctx, nodeID, req.Reason)
	default:
		err = fmt.Errorf("unknown feedback action %q", action)
	}
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}

	resp := newFeedbackResponse(result)
	return &GRPCFeedbackResponse{
		NodeID:            resp.NodeID,
		Action:            resp.Action,
		Confidence:        resp.Confidence,
		Utility:           resp.Utility,
		SourceID:          resp.SourceID,
		SourceCredibility: resp.SourceCredibility,
		Reason:            resp.Reason,
	}, nil
}

func (s *GRPCService) handlePing(_ interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req struct{}
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}

	if err := s.db.Ping(ctx); err != nil {
		return nil, status.Error(codes.Unavailable, err.Error())
	}

	return &struct{ Status string }{Status: "ok"}, nil
}

// ─── Streaming handlers ───────────────────────────────────────────────────────

func (s *GRPCService) handleStreamRetrieve(srv interface{}, stream grpc.ServerStream) error {
	var req GRPCRetrieveRequest
	if err := stream.RecvMsg(&req); err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}

	ctx := stream.Context()
	tenant := TenantFromContext(ctx)
	ns := req.Namespace
	if tenant != "" {
		ns = tenant + "/" + ns
	}

	h := s.db.Namespace(ns, namespace.ModeGeneral)

	var seedIDs []uuid.UUID
	for _, sid := range req.SeedIDs {
		id, err := uuid.Parse(sid)
		if err != nil {
			continue
		}
		seedIDs = append(seedIDs, id)
	}

	var sp core.ScoreParams
	if req.ScoreParams != nil {
		sp = core.ScoreParams{
			SimilarityWeight: req.ScoreParams.SimilarityWeight,
			ConfidenceWeight: req.ScoreParams.ConfidenceWeight,
			RecencyWeight:    req.ScoreParams.RecencyWeight,
			UtilityWeight:    req.ScoreParams.UtilityWeight,
			DecayAlpha:       req.ScoreParams.DecayAlpha,
		}
	}

	var asOf time.Time
	if req.AsOf != nil {
		asOf = *req.AsOf
	}
	var validAt, knownAt time.Time
	if req.ValidAt != nil {
		validAt = *req.ValidAt
	}
	if req.KnownAt != nil {
		knownAt = *req.KnownAt
	}

	results, err := h.Retrieve(ctx, client.RetrieveRequest{
		Vector:           req.Vector,
		Text:             req.Text,
		SeedIDs:          seedIDs,
		TopK:             req.TopK,
		CandidateK:       req.CandidateK,
		RerankK:          req.RerankK,
		Labels:           req.Labels,
		ScoreParams:      sp,
		AsOf:             asOf,
		ValidAt:          validAt,
		KnownAt:          knownAt,
		IncludeSourceIDs: req.IncludeSourceIDs,
		ExcludeSourceIDs: req.ExcludeSourceIDs,
	})
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}

	// Stream each result individually
	for _, r := range results {
		resp := newScoredNodeResponse(r)
		if err := stream.SendMsg(&resp); err != nil {
			return err
		}
	}
	return nil
}

// ─── Low-level store message types ────────────────────────────────────────────

func scopeNamespace(ctx context.Context, ns string) string {
	if tenant := TenantFromContext(ctx); tenant != "" {
		return tenant + "/" + ns
	}
	return ns
}

type GRPCCodec struct{}

func (GRPCCodec) Name() string { return "json" }

func (GRPCCodec) Marshal(v interface{}) ([]byte, error) {
	return json.Marshal(v)
}

func (GRPCCodec) Unmarshal(data []byte, v interface{}) error {
	return json.Unmarshal(data, v)
}

// FormatGRPCCodec returns a grpc.ServerOption that uses JSON encoding.
func FormatGRPCCodec() grpc.ServerOption {
	return grpc.ForceServerCodec(GRPCCodec{})
}

// suppress unused import warning
var _ = fmt.Sprintf
