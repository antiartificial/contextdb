package server

import (
	"fmt"
	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/internal/retrieval"
	"github.com/antiartificial/contextdb/pkg/client"
	"github.com/google/uuid"
	"github.com/graphql-go/graphql"
	"time"
)

func (s *GraphQLServer) resolveDeliverReviewHandoffWebhook(p graphql.ResolveParams) (interface{}, error) {
	ns := graphqlNamespace(p)
	mode, _ := p.Args["mode"].(string)
	after, _ := p.Args["after"].(time.Time)
	owner, _ := p.Args["owner"].(string)
	level, _ := p.Args["escalationLevel"].(string)
	limit, _ := p.Args["limit"].(int)
	targetURL, _ := p.Args["targetUrl"].(string)
	secret, _ := p.Args["secret"].(string)
	maxAttempts, _ := p.Args["maxAttempts"].(int)
	execute, _ := p.Args["execute"].(bool)
	timeoutMS, _ := p.Args["timeoutMs"].(int)
	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	return h.ReviewHandoffWebhookDeliver(p.Context, client.ReviewHandoffWebhookRequest{
		ReviewHandoffRequest: client.ReviewHandoffRequest{
			After:           after,
			Owner:           owner,
			EscalationLevel: level,
			Limit:           limit,
		},
		TargetURL:   targetURL,
		Secret:      secret,
		MaxAttempts: maxAttempts,
		Execute:     execute,
		Timeout:     time.Duration(timeoutMS) * time.Millisecond,
	})
}

func (s *GraphQLServer) resolveRetryReviewHandoffWebhook(p graphql.ResolveParams) (interface{}, error) {
	ns := graphqlNamespace(p)
	mode, _ := p.Args["mode"].(string)
	after, _ := p.Args["after"].(time.Time)
	rawDigestID, _ := p.Args["digestEventId"].(string)
	digestID, err := uuid.Parse(rawDigestID)
	if err != nil {
		return nil, fmt.Errorf("invalid digestEventId: %w", err)
	}
	targetURL, _ := p.Args["targetUrl"].(string)
	secret, _ := p.Args["secret"].(string)
	maxAttempts, _ := p.Args["maxAttempts"].(int)
	execute, _ := p.Args["execute"].(bool)
	timeoutMS, _ := p.Args["timeoutMs"].(int)
	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	return h.ReviewHandoffWebhookRetry(p.Context, client.ReviewHandoffRetryRequest{
		After:         after,
		DigestEventID: digestID,
		TargetURL:     targetURL,
		Secret:        secret,
		MaxAttempts:   maxAttempts,
		Execute:       execute,
		Timeout:       time.Duration(timeoutMS) * time.Millisecond,
	})
}

func (s *GraphQLServer) resolveRecordReviewDecision(p graphql.ResolveParams) (interface{}, error) {
	ns := graphqlNamespace(p)
	mode, _ := p.Args["mode"].(string)
	reviewID, _ := p.Args["reviewId"].(string)
	status, _ := p.Args["status"].(string)
	owner, _ := p.Args["owner"].(string)
	decision, _ := p.Args["decision"].(string)
	note, _ := p.Args["note"].(string)
	recheckAt, _ := p.Args["recheckAt"].(time.Time)
	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	return h.RecordReviewDecision(p.Context, client.ReviewDecisionRequest{
		ReviewID:  reviewID,
		Status:    status,
		Owner:     owner,
		Decision:  decision,
		Note:      note,
		RecheckAt: recheckAt,
	})
}

func (s *GraphQLServer) resolveRecordReviewEscalationDigest(p graphql.ResolveParams) (interface{}, error) {
	ns, mode, req := reviewQueueRequestFromGraphQL(p)
	note, _ := p.Args["note"].(string)
	h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
	return h.RecordReviewEscalationDigest(p.Context, req, note)
}

func (s *GraphQLServer) resolveFeedbackMutation(action string) graphql.FieldResolveFn {
	return func(p graphql.ResolveParams) (interface{}, error) {
		ns := graphqlNamespace(p)
		mode, _ := p.Args["mode"].(string)
		nodeIDRaw, _ := p.Args["nodeId"].(string)
		nodeID, err := uuid.Parse(nodeIDRaw)
		if err != nil {
			return nil, err
		}
		reason, _ := p.Args["reason"].(string)
		quality, _ := p.Args["quality"].(int)

		h := s.db.Namespace(ns, resolveModeForGraphQL(mode))
		var result client.FeedbackResult
		switch action {
		case "validate":
			result, err = h.ValidateClaim(p.Context, nodeID)
		case "refute":
			result, err = h.RefuteClaim(p.Context, nodeID, reason)
		case "useful":
			result, err = h.MarkUseful(p.Context, nodeID, quality)
		case "stale":
			result, err = h.MarkStale(p.Context, nodeID, reason)
		default:
			err = fmt.Errorf("unknown feedback action %q", action)
		}
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"nodeId":            result.NodeID.String(),
			"action":            result.Action,
			"confidence":        result.Confidence,
			"utility":           result.Utility,
			"sourceId":          result.SourceID,
			"sourceCredibility": result.SourceCredibility,
			"reason":            result.Reason,
		}, nil
	}
}

func graphQLEdgeFromSource(source interface{}) graphQLEdge {
	if edge, ok := source.(graphQLEdge); ok {
		return edge
	}
	if edge, ok := source.(*graphQLEdge); ok && edge != nil {
		return *edge
	}
	return graphQLEdge{}
}

func graphQLNodeFromSource(source interface{}) graphQLNode {
	if node, ok := source.(graphQLNode); ok {
		return node
	}
	if node, ok := source.(*graphQLNode); ok && node != nil {
		return *node
	}
	if node, ok := source.(core.Node); ok {
		return graphQLNode{Node: node}
	}
	return graphQLNode{}
}

func (e graphQLEdge) resolveNode(p graphql.ResolveParams, id uuid.UUID) (interface{}, error) {
	if e.Graph == nil {
		return nil, fmt.Errorf("graph resolver unavailable")
	}
	node, err := e.Graph.GetNode(p.Context, e.Edge.Namespace, id)
	if err != nil || node == nil {
		return nil, err
	}
	return graphQLNode{Node: *node}, nil
}

func resolveGraphQLNodeFloat(fn func(graphQLNode) float64) graphql.FieldResolveFn {
	return func(p graphql.ResolveParams) (interface{}, error) {
		return fn(graphQLNodeFromSource(p.Source)), nil
	}
}

func resolveScoreBreakdownFloat(fn func(core.ScoreBreakdown) float64) graphql.FieldResolveFn {
	return func(p graphql.ResolveParams) (interface{}, error) {
		breakdown, _ := p.Source.(core.ScoreBreakdown)
		return fn(breakdown), nil
	}
}

func citedClaimFromSource(source interface{}) retrieval.CitedClaim {
	if claim, ok := source.(retrieval.CitedClaim); ok {
		return claim
	}
	if claim, ok := source.(*retrieval.CitedClaim); ok && claim != nil {
		return *claim
	}
	return retrieval.CitedClaim{}
}

func narrativeReportFromSource(source interface{}) *retrieval.NarrativeReport {
	if report, ok := source.(*retrieval.NarrativeReport); ok && report != nil {
		return report
	}
	if report, ok := source.(retrieval.NarrativeReport); ok {
		return &report
	}
	return &retrieval.NarrativeReport{}
}

func knowledgeGapFromSource(source interface{}) retrieval.KnowledgeGap {
	if gap, ok := source.(retrieval.KnowledgeGap); ok {
		return gap
	}
	if gap, ok := source.(*retrieval.KnowledgeGap); ok && gap != nil {
		return *gap
	}
	return retrieval.KnowledgeGap{}
}

func gapReportFromSource(source interface{}) *retrieval.GapReport {
	if report, ok := source.(*retrieval.GapReport); ok && report != nil {
		return report
	}
	if report, ok := source.(retrieval.GapReport); ok {
		return &report
	}
	return &retrieval.GapReport{}
}

func resolveModeForGraphQL(mode string) namespace.Mode {
	return resolveMode(mode)
}

func float32sToFloat64s(v []float32) []float64 {
	if len(v) == 0 {
		return nil
	}
	out := make([]float64, len(v))
	for i, f := range v {
		out[i] = float64(f)
	}
	return out
}

func float32SliceArg(raw any) []float32 {
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]float32, 0, len(items))
	for _, item := range items {
		if v, ok := floatArg(item); ok {
			out = append(out, float32(v))
		}
	}
	return out
}

func filterList(raw any) ([]map[string]any, bool) {
	items, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out, true
}

func stringList(raw any) ([]string, bool) {
	items, ok := raw.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		switch v := item.(type) {
		case string:
			out = append(out, v)
		case fmt.Stringer:
			out = append(out, v.String())
		}
	}
	return out, len(out) > 0
}

func floatArg(raw any) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int32:
		return float64(v), true
	case int64:
		return float64(v), true
	default:
		return 0, false
	}
}

func graphQLTime(raw any) (time.Time, bool) {
	switch v := raw.(type) {
	case time.Time:
		return v, true
	case *time.Time:
		if v != nil {
			return *v, true
		}
	case string:
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}
