package dsl

import (
	"strings"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/retrieval"
	"github.com/antiartificial/contextdb/internal/store"
	"github.com/antiartificial/contextdb/pkg/client"
)

// Parse auto-detects CQL (starting with FIND) or pipe syntax and parses input.
func Parse(input string) (*Query, error) {
	trimmed := strings.TrimSpace(input)
	if len(trimmed) >= 4 && strings.EqualFold(trimmed[:4], "FIND") && (len(trimmed) == 4 || trimmed[4] == ' ' || trimmed[4] == '\t' || trimmed[4] == '\n') {
		return ParseCQL(trimmed)
	}
	return ParsePipe(trimmed)
}

// FilterClientResults applies DSL WHERE predicates to client retrieval results.
func FilterClientResults(results []client.Result, q *Query) []client.Result {
	if q == nil || len(q.Predicates) == 0 {
		return results
	}
	out := make([]client.Result, 0, len(results))
	for _, item := range results {
		if matchesAllPredicates(item.Node, q.Predicates) {
			out = append(out, item)
		}
	}
	return out
}

// ToRetrieveRequest converts a parsed Query AST into a client.RetrieveRequest.
// Fields not expressible in the DSL (Vector, Vectors, SeedIDs) remain at
// zero values — the caller must fill those in from context.
func ToRetrieveRequest(q *Query) client.RetrieveRequest {
	req := client.RetrieveRequest{
		Text: q.SearchText,
		TopK: q.Limit,
	}

	// Temporal
	if q.ValidAt != nil {
		req.AsOf = *q.ValidAt
		req.ValidAt = *q.ValidAt
	}
	if q.KnownAt != nil {
		req.KnownAt = *q.KnownAt
	}

	// Score weights
	req.ScoreParams = buildScoreParams(q)

	// Graph traversal
	if q.Graph != nil && len(q.Graph.Edges) > 0 {
		req.Strategy = buildStrategy(q)
	}

	// Labels extracted from predicates
	req.Labels = extractLabels(q.Predicates)

	// Counterfactual source exclusion
	req.ExcludeSourceIDs = q.ExcludeSourceIDs

	return req
}

func buildScoreParams(q *Query) core.ScoreParams {
	p := core.ScoreParams{}
	if q.Weights.Similarity >= 0 {
		p.SimilarityWeight = q.Weights.Similarity
	}
	if q.Weights.Confidence >= 0 {
		p.ConfidenceWeight = q.Weights.Confidence
	}
	if q.Weights.Recency >= 0 {
		p.RecencyWeight = q.Weights.Recency
	}
	if q.Weights.Utility >= 0 {
		p.UtilityWeight = q.Weights.Utility
	}
	if q.ValidAt != nil {
		p.AsOf = *q.ValidAt
	}
	return p
}

func buildStrategy(q *Query) retrieval.HybridStrategy {
	s := retrieval.HybridStrategy{
		VectorWeight: 0.45,
		GraphWeight:  0.40,
	}

	maxDepth := 0
	var edgeTypes []string
	for _, e := range q.Graph.Edges {
		edgeTypes = append(edgeTypes, e.Type)
		if e.MaxDepth > maxDepth {
			maxDepth = e.MaxDepth
		}
	}
	if maxDepth == 0 {
		maxDepth = 2
	}
	s.MaxDepth = maxDepth
	s.Traversal = store.StrategyWaterCircle

	s.EdgeTypes = edgeTypes

	return s
}

// FilterResults applies DSL WHERE predicates (confidence, source_id, label,
// and property comparisons) to scored retrieval results so predicates that
// cannot be pushed down to storage are still enforced faithfully.
func FilterResults(results []core.ScoredNode, q *Query) []core.ScoredNode {
	if q == nil || len(q.Predicates) == 0 {
		return results
	}
	out := make([]core.ScoredNode, 0, len(results))
	for _, item := range results {
		if matchesAllPredicates(item.Node, q.Predicates) {
			out = append(out, item)
		}
	}
	return out
}

func matchesAllPredicates(n core.Node, preds []Predicate) bool {
	for _, p := range preds {
		if !matchesPredicate(n, p) {
			return false
		}
	}
	return true
}

func matchesPredicate(n core.Node, p Predicate) bool {
	switch p.Field {
	case "label":
		switch p.Op {
		case OpEq:
			return n.HasLabel(p.Value.Str)
		case OpNeq:
			return !n.HasLabel(p.Value.Str)
		case OpIn:
			for _, lbl := range p.Value.Strings {
				if n.HasLabel(lbl) {
					return true
				}
			}
			return false
		}
	case "confidence":
		return compareFloat(n.Confidence, p.Op, p.Value.Num)
	case "source_id", "source":
		sid, _ := n.Properties["source_id"].(string)
		return compareString(sid, p.Op, p.Value)
	default:
		val, ok := n.Properties[p.Field]
		if !ok {
			return false
		}
		switch typed := val.(type) {
		case string:
			return compareString(typed, p.Op, p.Value)
		case float64:
			return compareFloat(typed, p.Op, p.Value.Num)
		case int:
			return compareFloat(float64(typed), p.Op, p.Value.Num)
		}
	}
	return true
}

func compareFloat(lhs float64, op CompareOp, rhs float64) bool {
	switch op {
	case OpEq:
		return lhs == rhs
	case OpNeq:
		return lhs != rhs
	case OpGt:
		return lhs > rhs
	case OpGte:
		return lhs >= rhs
	case OpLt:
		return lhs < rhs
	case OpLte:
		return lhs <= rhs
	default:
		return false
	}
}

func compareString(lhs string, op CompareOp, v Value) bool {
	switch op {
	case OpEq:
		return lhs == v.Str
	case OpNeq:
		return lhs != v.Str
	case OpIn:
		for _, candidate := range v.Strings {
			if lhs == candidate {
				return true
			}
		}
		return false
	default:
		return false
	}
}

// extractLabels pulls "label" predicates out as string labels.
func extractLabels(preds []Predicate) []string {
	var labels []string
	for _, p := range preds {
		if p.Field != "label" {
			continue
		}
		switch p.Op {
		case OpEq:
			if p.Value.Type == ValString {
				labels = append(labels, p.Value.Str)
			}
		case OpIn:
			labels = append(labels, p.Value.Strings...)
		}
	}
	return labels
}
