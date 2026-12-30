package server

import (
	"fmt"
	"github.com/antiartificial/contextdb/internal/buildinfo"
	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store/postgres"
	"github.com/antiartificial/contextdb/pkg/client"
	"github.com/google/uuid"
	"github.com/graphql-go/graphql"
	"strings"
	"time"
)

func (s *GraphQLServer) resolveSearch(p graphql.ResolveParams) (interface{}, error) {
	ns := graphqlNamespace(p)
	mode, _ := p.Args["mode"].(string)
	query, _ := p.Args["query"].(string)
	limit, _ := p.Args["limit"].(int)
	if limit <= 0 {
		limit = 10
	}
	if limit > maxGraphQLSearchRows {
		limit = maxGraphQLSearchRows
	}
	filter, _ := p.Args["filter"].(map[string]any)

	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	results, err := h.Retrieve(p.Context, client.RetrieveRequest{Text: query, TopK: limit})
	if err != nil {
		return nil, err
	}
	nodes := make([]graphQLNode, 0, len(results))
	for _, r := range results {
		gn := graphQLNode{
			Node:            r.Node,
			Score:           r.Score,
			SimilarityScore: r.SimilarityScore,
			ConfidenceScore: r.ConfidenceScore,
			RecencyScore:    r.RecencyScore,
			UtilityScore:    r.UtilityScore,
			Breakdown:       r.Breakdown,
			RetrievalSource: r.RetrievalSource,
		}
		ok, err := s.matchesGraphQLFilter(p, gn, query, filter)
		if err != nil {
			return nil, err
		}
		if ok {
			nodes = append(nodes, gn)
		}
	}

	if len(nodes) == 0 {
		fallback, err := s.scanGraphQLSearch(p, ns, query, filter, limit)
		if err != nil {
			return nil, err
		}
		nodes = fallback
	}

	if len(nodes) > limit {
		nodes = nodes[:limit]
	}
	return graphQLSearchResult{Nodes: nodes, TotalCount: len(nodes)}, nil
}

func (s *GraphQLServer) resolveExplainRank(p graphql.ResolveParams) (interface{}, error) {
	ns := graphqlNamespace(p)
	mode, _ := p.Args["mode"].(string)
	nodeID, err := uuid.Parse(fmt.Sprint(p.Args["nodeId"]))
	if err != nil {
		return nil, fmt.Errorf("invalid nodeId: %w", err)
	}
	otherNodeID, err := uuid.Parse(fmt.Sprint(p.Args["otherNodeId"]))
	if err != nil {
		return nil, fmt.Errorf("invalid otherNodeId: %w", err)
	}
	text, _ := p.Args["text"].(string)
	maxDepth, _ := p.Args["maxDepth"].(int)

	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	return h.ExplainRank(p.Context, client.ExplainRankRequest{
		NodeID:      nodeID,
		OtherNodeID: otherNodeID,
		Text:        text,
		Vector:      float32SliceArg(p.Args["vector"]),
		MaxDepth:    maxDepth,
	})
}

func (s *GraphQLServer) resolveNarrative(p graphql.ResolveParams) (interface{}, error) {
	ns := graphqlNamespace(p)
	mode, _ := p.Args["mode"].(string)
	nodeIDRaw, _ := p.Args["nodeId"].(string)
	nodeID, err := uuid.Parse(nodeIDRaw)
	if err != nil {
		return nil, err
	}
	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	return h.Explain(p.Context, nodeID)
}

func (s *GraphQLServer) resolveKnowledgeGaps(p graphql.ResolveParams) (interface{}, error) {
	ns := graphqlNamespace(p)
	mode, _ := p.Args["mode"].(string)
	topK, _ := p.Args["topK"].(int)
	minGapSize, _ := p.Args["minGapSize"].(float64)
	maxGaps, _ := p.Args["maxGaps"].(int)
	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	return h.KnowledgeGaps(p.Context, client.GapRequest{
		TopK:       topK,
		MinGapSize: minGapSize,
		MaxGaps:    maxGaps,
	})
}

func (s *GraphQLServer) resolveAcquisitionPlan(p graphql.ResolveParams) (interface{}, error) {
	ns := graphqlNamespace(p)
	mode, _ := p.Args["mode"].(string)
	topK, _ := p.Args["topK"].(int)
	minGapSize, _ := p.Args["minGapSize"].(float64)
	maxGaps, _ := p.Args["maxGaps"].(int)
	budget, _ := p.Args["budget"].(int)
	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	return h.AcquisitionPlan(p.Context, client.AcquisitionPlanRequest{
		TopK:       topK,
		MinGapSize: minGapSize,
		MaxGaps:    maxGaps,
		Budget:     budget,
	})
}

func (s *GraphQLServer) resolveVersionInfo(p graphql.ResolveParams) (interface{}, error) {
	return buildinfo.Current(postgres.AvailableMigrations()), nil
}

func (s *GraphQLServer) resolveFeatures(p graphql.ResolveParams) (interface{}, error) {
	return buildinfo.Features(), nil
}

func (s *GraphQLServer) resolveMigrations(p graphql.ResolveParams) (interface{}, error) {
	return postgres.AvailableMigrations(), nil
}

func (s *GraphQLServer) resolveFeedbackEvents(p graphql.ResolveParams) (interface{}, error) {
	ns := graphqlNamespace(p)
	mode, _ := p.Args["mode"].(string)
	after, _ := p.Args["after"].(time.Time)
	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	return h.FeedbackEvents(p.Context, after)
}

func (s *GraphQLServer) resolveSourceTrustTimeline(p graphql.ResolveParams) (interface{}, error) {
	ns := graphqlNamespace(p)
	mode, _ := p.Args["mode"].(string)
	sourceID, _ := p.Args["sourceId"].(string)
	after, _ := p.Args["after"].(time.Time)
	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	return h.SourceTrustTimeline(p.Context, sourceID, after)
}

func (s *GraphQLServer) resolveReviewQueue(p graphql.ResolveParams) (interface{}, error) {
	ns, mode, req := reviewQueueRequestFromGraphQL(p)
	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	return h.ReviewQueue(p.Context, req)
}

func (s *GraphQLServer) resolveReviewEscalationDigest(p graphql.ResolveParams) (interface{}, error) {
	ns, mode, req := reviewQueueRequestFromGraphQL(p)
	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	return h.ReviewEscalationDigest(p.Context, req)
}

func reviewQueueRequestFromGraphQL(p graphql.ResolveParams) (string, string, client.ReviewQueueRequest) {
	ns := graphqlNamespace(p)
	mode, _ := p.Args["mode"].(string)
	after, _ := p.Args["after"].(time.Time)
	threshold, _ := p.Args["lowConfidenceThreshold"].(float64)
	sourceTrustThreshold, _ := p.Args["sourceTrustThreshold"].(float64)
	sourceTrustDropThreshold, _ := p.Args["sourceTrustDropThreshold"].(float64)
	sourceRefutationThreshold, _ := p.Args["sourceRefutationThreshold"].(int)
	escalationAfterHours, _ := p.Args["escalationAfterHours"].(float64)
	sourceAnomalyEscalationPriority, _ := p.Args["sourceAnomalyEscalationPriority"].(float64)
	types, _ := stringList(p.Args["types"])
	sourceID, _ := p.Args["sourceId"].(string)
	status, _ := p.Args["status"].(string)
	owner, _ := p.Args["owner"].(string)
	limit, _ := p.Args["limit"].(int)
	return ns, mode, client.ReviewQueueRequest{
		After:                           after,
		LowConfidenceThreshold:          threshold,
		SourceTrustThreshold:            sourceTrustThreshold,
		SourceTrustDropThreshold:        sourceTrustDropThreshold,
		SourceRefutationThreshold:       sourceRefutationThreshold,
		EscalationAfter:                 time.Duration(escalationAfterHours * float64(time.Hour)),
		SourceAnomalyEscalationPriority: sourceAnomalyEscalationPriority,
		Types:                           types,
		SourceID:                        sourceID,
		Status:                          status,
		Owner:                           owner,
		Limit:                           limit,
	}
}

func (s *GraphQLServer) resolveReviewDecisions(p graphql.ResolveParams) (interface{}, error) {
	ns := graphqlNamespace(p)
	mode, _ := p.Args["mode"].(string)
	after, _ := p.Args["after"].(time.Time)
	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	return h.ReviewDecisions(p.Context, after)
}

func (s *GraphQLServer) resolveReviewEscalationDigests(p graphql.ResolveParams) (interface{}, error) {
	ns := graphqlNamespace(p)
	mode, _ := p.Args["mode"].(string)
	after, _ := p.Args["after"].(time.Time)
	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	return h.ReviewEscalationDigests(p.Context, after)
}

func (s *GraphQLServer) resolveReviewHandoffs(p graphql.ResolveParams) (interface{}, error) {
	ns := graphqlNamespace(p)
	mode, _ := p.Args["mode"].(string)
	after, _ := p.Args["after"].(time.Time)
	owner, _ := p.Args["owner"].(string)
	level, _ := p.Args["escalationLevel"].(string)
	limit, _ := p.Args["limit"].(int)
	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	return h.ReviewHandoffs(p.Context, client.ReviewHandoffRequest{
		After:           after,
		Owner:           owner,
		EscalationLevel: level,
		Limit:           limit,
	})
}

func (s *GraphQLServer) resolveReviewHandoffWebhookPlan(p graphql.ResolveParams) (interface{}, error) {
	ns := graphqlNamespace(p)
	mode, _ := p.Args["mode"].(string)
	after, _ := p.Args["after"].(time.Time)
	owner, _ := p.Args["owner"].(string)
	level, _ := p.Args["escalationLevel"].(string)
	limit, _ := p.Args["limit"].(int)
	targetURL, _ := p.Args["targetUrl"].(string)
	secret, _ := p.Args["secret"].(string)
	maxAttempts, _ := p.Args["maxAttempts"].(int)
	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	return h.ReviewHandoffWebhookPlan(p.Context, client.ReviewHandoffWebhookRequest{
		ReviewHandoffRequest: client.ReviewHandoffRequest{
			After:           after,
			Owner:           owner,
			EscalationLevel: level,
			Limit:           limit,
		},
		TargetURL:   targetURL,
		Secret:      secret,
		MaxAttempts: maxAttempts,
	})
}

func (s *GraphQLServer) resolveReviewHandoffDeliveryReceipts(p graphql.ResolveParams) (interface{}, error) {
	ns := graphqlNamespace(p)
	mode, _ := p.Args["mode"].(string)
	after, _ := p.Args["after"].(time.Time)
	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	return h.ReviewHandoffDeliveryReceipts(p.Context, after)
}

func (s *GraphQLServer) resolveReviewHandoffRetryCandidates(p graphql.ResolveParams) (interface{}, error) {
	ns := graphqlNamespace(p)
	mode, _ := p.Args["mode"].(string)
	after, _ := p.Args["after"].(time.Time)
	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	return h.ReviewHandoffRetryCandidates(p.Context, after)
}

func (s *GraphQLServer) resolveReviewHandoffRetryRecommendations(p graphql.ResolveParams) (interface{}, error) {
	ns := graphqlNamespace(p)
	mode, _ := p.Args["mode"].(string)
	after, _ := p.Args["after"].(time.Time)
	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	return h.ReviewHandoffRetryRecommendations(p.Context, after, time.Time{})
}

func (s *GraphQLServer) resolveReviewHandoffRetryFatigue(p graphql.ResolveParams) (interface{}, error) {
	ns := graphqlNamespace(p)
	mode, _ := p.Args["mode"].(string)
	after, _ := p.Args["after"].(time.Time)
	preset, _ := p.Args["preset"].(string)
	owner, _ := p.Args["owner"].(string)
	escalationLevel, _ := p.Args["escalationLevel"].(string)
	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	return h.ReviewHandoffRetryFatigueFiltered(p.Context, client.ReviewHandoffRetryFatigueRequest{
		After:           after,
		Preset:          preset,
		Owner:           owner,
		EscalationLevel: escalationLevel,
	})
}

func (s *GraphQLServer) scanGraphQLSearch(p graphql.ResolveParams, ns, query string, filter map[string]any, limit int) ([]graphQLNode, error) {
	asOf := time.Now()
	if t, ok := graphQLTime(filter["validAt"]); ok {
		asOf = t
	}
	all, err := s.graph.ValidAt(p.Context, ns, asOf, nil)
	if err != nil {
		return nil, err
	}
	out := make([]graphQLNode, 0, len(all))
	needle := strings.ToLower(strings.TrimSpace(query))
	for _, node := range all {
		text := strings.ToLower(core.NodeText(node))
		if needle != "" && !strings.Contains(text, needle) {
			if content, _ := filter["contentContains"].(string); strings.TrimSpace(content) == "" {
				continue
			}
		}
		gn := graphQLNode{
			Node:            node,
			Score:           1,
			SimilarityScore: 1,
			ConfidenceScore: node.Confidence,
			RecencyScore:    1,
			UtilityScore:    1,
			Breakdown: core.ScoreBreakdown{
				Similarity: 1,
			},
			RetrievalSource: "scan",
		}
		ok, err := s.matchesGraphQLFilter(p, gn, query, filter)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, gn)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (s *GraphQLServer) matchesGraphQLFilter(p graphql.ResolveParams, node graphQLNode, query string, filter map[string]any) (bool, error) {
	if len(filter) == 0 {
		return true, nil
	}
	if filters, ok := filterList(filter["and"]); ok {
		for _, f := range filters {
			ok, err := s.matchesGraphQLFilter(p, node, query, f)
			if err != nil || !ok {
				return ok, err
			}
		}
	}
	if filters, ok := filterList(filter["or"]); ok && len(filters) > 0 {
		anyMatch := false
		for _, f := range filters {
			ok, err := s.matchesGraphQLFilter(p, node, query, f)
			if err != nil {
				return false, err
			}
			anyMatch = anyMatch || ok
		}
		if !anyMatch {
			return false, nil
		}
	}
	if raw, ok := filter["not"].(map[string]any); ok {
		matches, err := s.matchesGraphQLFilter(p, node, query, raw)
		if err != nil || matches {
			return false, err
		}
	}
	if content, _ := filter["contentContains"].(string); content != "" {
		if !strings.Contains(strings.ToLower(core.NodeText(node.Node)), strings.ToLower(content)) {
			return false, nil
		}
	}
	if min, ok := floatArg(filter["similarityMin"]); ok && node.SimilarityScore < min {
		return false, nil
	}
	if t, ok := graphQLTime(filter["validAt"]); ok && !node.Node.IsValidAt(t) {
		return false, nil
	}
	if t, ok := graphQLTime(filter["validFromBefore"]); ok && !node.Node.ValidFrom.Before(t) {
		return false, nil
	}
	if t, ok := graphQLTime(filter["validToAfter"]); ok {
		if node.Node.ValidUntil == nil || !node.Node.ValidUntil.After(t) {
			return false, nil
		}
	}
	if ok, err := s.matchesGraphQLEdgeFilters(p, node.Node, filter); err != nil || !ok {
		return ok, err
	}
	if ok, err := s.matchesGraphQLSourceFilters(p, node.Node, filter); err != nil || !ok {
		return ok, err
	}
	return true, nil
}

func (s *GraphQLServer) matchesGraphQLEdgeFilters(p graphql.ResolveParams, node core.Node, filter map[string]any) (bool, error) {
	ids, hasIDs := stringList(filter["hasEdgeTo"])
	types, hasTypes := stringList(filter["edgeTypes"])
	minWeight, hasMinWeight := floatArg(filter["edgeWeightMin"])
	if !hasIDs && !hasTypes && !hasMinWeight {
		return true, nil
	}
	edges, err := s.graph.EdgesFrom(p.Context, node.Namespace, node.ID, types)
	if err != nil {
		return false, err
	}
	for _, edge := range edges {
		if hasMinWeight && edge.Weight < minWeight {
			continue
		}
		if hasIDs {
			for _, id := range ids {
				if edge.Dst.String() == id {
					return true, nil
				}
			}
			continue
		}
		return true, nil
	}
	return false, nil
}

func (s *GraphQLServer) matchesGraphQLSourceFilters(p graphql.ResolveParams, node core.Node, filter map[string]any) (bool, error) {
	min, hasMin := floatArg(filter["sourceCredibilityMin"])
	max, hasMax := floatArg(filter["sourceCredibilityMax"])
	if !hasMin && !hasMax {
		return true, nil
	}
	sourceID, _ := node.Properties["source_id"].(string)
	if sourceID == "" {
		return false, nil
	}
	src, err := s.graph.GetSourceByExternalID(p.Context, node.Namespace, sourceID)
	if err != nil || src == nil {
		return false, err
	}
	cred := src.EffectiveCredibility()
	if hasMin && cred < min {
		return false, nil
	}
	if hasMax && cred > max {
		return false, nil
	}
	return true, nil
}
