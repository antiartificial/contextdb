package server

import (
	"context"
	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store"
	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"time"
)

func (s *GRPCService) handleGetNode(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req grpcGetNodeReq
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	id, err := uuid.Parse(req.ID)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid id: "+err.Error())
	}
	node, err := s.graph.GetNode(ctx, scopeNamespace(ctx, req.Namespace), id)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &grpcNodeResp{Node: node, Found: node != nil}, nil
}

func (s *GRPCService) handleGetNodeByFingerprint(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req grpcGetNodeByFingerprintReq
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	node, err := s.graph.GetNodeByFingerprint(ctx, scopeNamespace(ctx, req.Namespace), req.Fingerprint)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &grpcNodeResp{Node: node, Found: node != nil}, nil
}

func (s *GRPCService) handleTouchNode(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req grpcTouchNodeReq
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	id, err := uuid.Parse(req.ID)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid id: "+err.Error())
	}
	if err := s.graph.TouchNode(ctx, scopeNamespace(ctx, req.Namespace), id, req.At); err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &struct{}{}, nil
}

func (s *GRPCService) handleUpsertNode(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req grpcUpsertNodeReq
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	req.Node.Namespace = scopeNamespace(ctx, req.Node.Namespace)
	if err := s.graph.UpsertNode(ctx, req.Node); err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &struct{}{}, nil
}

func (s *GRPCService) handleUpsertNodeIfVersion(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req grpcUpsertNodeIfVersionReq
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	req.Node.Namespace = scopeNamespace(ctx, req.Node.Namespace)
	conditional, ok := s.graph.(store.ConditionalNodeStore)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "conditional node updates unavailable")
	}
	updated, err := conditional.UpsertNodeIfVersion(ctx, req.Node, req.ExpectedVersion)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &struct {
		Updated bool `json:"updated"`
	}{Updated: updated}, nil
}

func (s *GRPCService) handleUpsertNodeAndEdgeIfVersion(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req grpcUpsertNodeAndEdgeIfVersionReq
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if req.Edge.Namespace != "" && req.Edge.Namespace != req.Node.Namespace {
		return nil, status.Error(codes.InvalidArgument, "edge namespace must match node namespace")
	}
	scoped := scopeNamespace(ctx, req.Node.Namespace)
	req.Node.Namespace = scoped
	req.Edge.Namespace = scoped
	atomic, ok := s.graph.(store.AtomicNodeEdgeStore)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "atomic node and edge updates unavailable")
	}
	updated, err := atomic.UpsertNodeAndEdgeIfVersion(ctx, req.Node, req.ExpectedVersion, req.Edge)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &struct {
		Updated bool `json:"updated"`
	}{Updated: updated}, nil
}

func (s *GRPCService) handleNodeHistory(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req grpcHistoryReq
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	id, err := uuid.Parse(req.ID)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid id: "+err.Error())
	}
	nodes, err := s.graph.History(ctx, scopeNamespace(ctx, req.Namespace), id)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &grpcHistoryResp{Nodes: nodes}, nil
}

func (s *GRPCService) handleRetractNode(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req struct {
		Namespace string    `json:"namespace"`
		ID        string    `json:"id"`
		Reason    string    `json:"reason"`
		At        time.Time `json:"at"`
	}
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	id, err := uuid.Parse(req.ID)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid id: "+err.Error())
	}
	if err := s.graph.RetractNode(ctx, scopeNamespace(ctx, req.Namespace), id, req.Reason, req.At); err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &struct{}{}, nil
}

func (s *GRPCService) handleSearchText(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req struct {
		Query store.TextQuery `json:"query"`
	}
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	req.Query.Namespace = scopeNamespace(ctx, req.Query.Namespace)
	lexical, ok := s.graph.(store.LexicalIndex)
	if !ok {
		return &struct {
			Results []core.ScoredNode `json:"results"`
		}{}, nil
	}
	results, err := lexical.SearchText(ctx, req.Query)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &struct {
		Results []core.ScoredNode `json:"results"`
	}{Results: results}, nil
}

func (s *GRPCService) handleValidAt(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req struct {
		Namespace string    `json:"namespace"`
		AsOf      time.Time `json:"as_of"`
		Labels    []string  `json:"labels"`
	}
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	nodes, err := s.graph.ValidAt(ctx, scopeNamespace(ctx, req.Namespace), req.AsOf, req.Labels)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &struct {
		Nodes []core.Node `json:"nodes"`
	}{Nodes: nodes}, nil
}

func (s *GRPCService) handleDiff(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req struct {
		Namespace string    `json:"namespace"`
		From      time.Time `json:"from"`
		To        time.Time `json:"to"`
	}
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	diffs, err := s.graph.Diff(ctx, scopeNamespace(ctx, req.Namespace), req.From, req.To)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &struct {
		Diffs []store.NodeDiff `json:"diffs"`
	}{Diffs: diffs}, nil
}

func (s *GRPCService) handleUpsertEdge(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req grpcUpsertEdgeReq
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	req.Edge.Namespace = scopeNamespace(ctx, req.Edge.Namespace)
	if err := s.graph.UpsertEdge(ctx, req.Edge); err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &struct{}{}, nil
}

func (s *GRPCService) handleInvalidateEdge(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req grpcInvalidateEdgeReq
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	id, err := uuid.Parse(req.ID)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid id: "+err.Error())
	}
	if err := s.graph.InvalidateEdge(ctx, scopeNamespace(ctx, req.Namespace), id, req.At); err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &struct{}{}, nil
}

func (s *GRPCService) handleEdges(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req grpcEdgesReq
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	nodeID, err := uuid.Parse(req.NodeID)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid node_id: "+err.Error())
	}
	ns := scopeNamespace(ctx, req.Namespace)
	var edges []core.Edge
	switch req.Direction {
	case "to":
		edges, err = s.graph.EdgesTo(ctx, ns, nodeID, req.EdgeTypes)
	default:
		edges, err = s.graph.EdgesFrom(ctx, ns, nodeID, req.EdgeTypes)
	}
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &grpcEdgesResp{Edges: edges}, nil
}

func (s *GRPCService) handleWalkGraph(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req grpcWalkReq
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	var seedIDs []uuid.UUID
	for _, sid := range req.SeedIDs {
		id, err := uuid.Parse(sid)
		if err != nil {
			continue
		}
		seedIDs = append(seedIDs, id)
	}
	nodes, err := s.graph.Walk(ctx, store.WalkQuery{
		Namespace: scopeNamespace(ctx, req.Namespace),
		SeedIDs:   seedIDs,
		EdgeTypes: req.EdgeTypes,
		MaxDepth:  req.MaxDepth,
		Strategy:  store.TraversalStrategy(req.Strategy),
		MinWeight: req.MinWeight,
		AsOf:      req.AsOf,
		KnownAt:   req.KnownAt,
	})
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &grpcWalkResp{Nodes: nodes}, nil
}

func (s *GRPCService) handleManageSource(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req grpcManageSourceReq
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	switch req.Action {
	case "upsert":
		req.Source.Namespace = scopeNamespace(ctx, req.Source.Namespace)
		if err := s.graph.UpsertSource(ctx, req.Source); err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		return &grpcManageSourceResp{}, nil
	case "get":
		src, err := s.graph.GetSourceByExternalID(ctx, scopeNamespace(ctx, req.Namespace), req.ExternalID)
		if err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		return &grpcManageSourceResp{Source: src}, nil
	case "update_credibility":
		id, err := uuid.Parse(req.SourceID)
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "invalid source_id: "+err.Error())
		}
		if err := s.graph.UpdateCredibility(ctx, scopeNamespace(ctx, req.Namespace), id, req.Delta); err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		return &grpcManageSourceResp{}, nil
	default:
		return nil, status.Error(codes.InvalidArgument, "unknown action: "+req.Action)
	}
}

func (s *GRPCService) handleVectorIndex(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req grpcVectorIndexReq
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	switch req.Action {
	case "index":
		req.Entry.Namespace = scopeNamespace(ctx, req.Entry.Namespace)
		if err := s.vecs.Index(ctx, req.Entry); err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		return &struct{}{}, nil
	case "delete":
		id, err := uuid.Parse(req.ID)
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "invalid id: "+err.Error())
		}
		if err := s.vecs.Delete(ctx, scopeNamespace(ctx, req.NS), id); err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		return &struct{}{}, nil
	case "delete_by_node":
		id, err := uuid.Parse(req.ID)
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, "invalid id: "+err.Error())
		}
		deleter, ok := s.vecs.(interface {
			DeleteByNodeID(ctx context.Context, ns string, nodeID uuid.UUID) (int, error)
		})
		if !ok {
			return &struct {
				Deleted int `json:"deleted"`
			}{Deleted: 0}, nil
		}
		n, err := deleter.DeleteByNodeID(ctx, scopeNamespace(ctx, req.NS), id)
		if err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		return &struct {
			Deleted int `json:"deleted"`
		}{Deleted: n}, nil
	default:
		return nil, status.Error(codes.InvalidArgument, "unknown action: "+req.Action)
	}
}

func (s *GRPCService) handleVectorSearch(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req grpcVectorSearchReq
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	req.Query.Namespace = scopeNamespace(ctx, req.Query.Namespace)
	results, err := s.vecs.Search(ctx, req.Query)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &grpcVectorSearchResp{Results: results}, nil
}

func (s *GRPCService) handleKV(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req grpcKVReq
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	key := scopeNamespace(ctx, req.Key)
	switch req.Action {
	case "get":
		val, err := s.kv.Get(ctx, key)
		if err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		return &grpcKVResp{Value: val}, nil
	case "set":
		if err := s.kv.Set(ctx, key, req.Value, req.TTL); err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		return &grpcKVResp{}, nil
	case "delete":
		if err := s.kv.Delete(ctx, key); err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		return &grpcKVResp{}, nil
	default:
		return nil, status.Error(codes.InvalidArgument, "unknown action: "+req.Action)
	}
}

func (s *GRPCService) handleEventAppend(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req grpcEventAppendReq
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	req.Event.Namespace = scopeNamespace(ctx, req.Event.Namespace)
	if err := s.log.Append(ctx, req.Event); err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &struct{}{}, nil
}

func (s *GRPCService) handleEventSince(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req grpcEventSinceReq
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	events, err := s.log.Since(ctx, scopeNamespace(ctx, req.Namespace), req.After)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &grpcEventSinceResp{Events: events}, nil
}

func (s *GRPCService) handleEventSinceAll(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req grpcEventSinceReq
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	events, err := s.log.SinceAll(ctx, scopeNamespace(ctx, req.Namespace), req.After)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &grpcEventSinceResp{Events: events}, nil
}

func (s *GRPCService) handleEventMarkProcessed(srv interface{}, ctx context.Context, dec func(interface{}) error, _ grpc.UnaryServerInterceptor) (interface{}, error) {
	var req grpcEventMarkProcessedReq
	if err := dec(&req); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	id, err := uuid.Parse(req.EventID)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid event_id: "+err.Error())
	}
	if err := s.log.MarkProcessed(ctx, id); err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	return &struct{}{}, nil
}

// GRPCCodec is a JSON codec for gRPC (used without protobuf codegen).
