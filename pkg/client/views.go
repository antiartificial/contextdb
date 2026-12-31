package client

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/antiartificial/contextdb/internal/namespace"
)

// ViewLayer configures one namespace contributing to a cross-namespace virtual read view.
type ViewLayer struct {
	Namespace string         `json:"namespace"`
	Weight    float64        `json:"weight,omitempty"`
	Mode      namespace.Mode `json:"mode,omitempty"`
}

// ViewRetrieveRequest queries multiple namespaces through a single ranked virtual read view.
type ViewRetrieveRequest struct {
	Layers []ViewLayer     `json:"layers"`
	Query  RetrieveRequest `json:"query"`
}

// ViewResult pairs a standard retrieval result with its originating layer and priority weighting.
type ViewResult struct {
	Result
	LayerNamespace string  `json:"layer_namespace"`
	LayerWeight    float64 `json:"layer_weight"`
	RawScore       float64 `json:"raw_score"`
}

// BudgetedViewRetrieveResult wraps virtual view results with token-budget accounting.
type BudgetedViewRetrieveResult struct {
	Results        []ViewResult `json:"results"`
	TokenBudget    int          `json:"token_budget"`
	TokensUsed     int          `json:"tokens_used"`
	CountingMethod string       `json:"counting_method"`
	OmittedCount   int          `json:"omitted_count"`
	Truncated      bool         `json:"truncated"`
}

// ViewHandle represents a read-only virtual view spanning one or more namespaces.
type ViewHandle struct {
	db     *DB
	layers []ViewLayer
}

// View returns a read-only cross-namespace view ordered by layer priority.
func (db *DB) View(layers ...ViewLayer) *ViewHandle {
	copied := make([]ViewLayer, len(layers))
	copy(copied, layers)
	return &ViewHandle{db: db, layers: copied}
}

// RetrieveView executes a one-shot weighted retrieval across multiple namespaces.
func (db *DB) RetrieveView(ctx context.Context, req ViewRetrieveRequest) ([]ViewResult, error) {
	return db.View(req.Layers...).Retrieve(ctx, req.Query)
}

// Retrieve queries every layer in the view, applies per-layer priority weights,
// deduplicates matching claims by fingerprint or node ID, and returns ranked results.
func (v *ViewHandle) Retrieve(ctx context.Context, req RetrieveRequest) ([]ViewResult, error) {
	if len(v.layers) == 0 {
		return nil, fmt.Errorf("virtual view: at least one layer is required")
	}

	type candidate struct {
		result     ViewResult
		layerOrder int
	}
	bestByKey := make(map[string]candidate)

	for idx, layer := range v.layers {
		nsName := strings.TrimSpace(layer.Namespace)
		if nsName == "" {
			return nil, fmt.Errorf("virtual view: layer %d namespace is required", idx)
		}
		weight := layer.Weight
		if weight <= 0 {
			weight = 1.0
		}
		mode := layer.Mode
		if mode == "" {
			mode = namespace.ModeGeneral
		}

		layerReq := req
		layerReq.MaxTokens = 0
		layerReq.TokenCounter = nil
		results, err := v.db.Namespace(nsName, mode).Retrieve(ctx, layerReq)
		if err != nil {
			return nil, fmt.Errorf("virtual view layer %q: %w", nsName, err)
		}

		for _, r := range results {
			rawScore := r.Score
			r.Score = rawScore * weight
			if r.RetrievalSource == "" {
				r.RetrievalSource = "view:" + nsName
			} else {
				r.RetrievalSource = r.RetrievalSource + "+view:" + nsName
			}
			vr := ViewResult{
				Result:         r,
				LayerNamespace: nsName,
				LayerWeight:    weight,
				RawScore:       rawScore,
			}
			key := r.Node.Fingerprint
			if key == "" {
				key = r.Node.ID.String()
			}
			prev, exists := bestByKey[key]
			if !exists || vr.Score > prev.result.Score || (vr.Score == prev.result.Score && idx < prev.layerOrder) {
				bestByKey[key] = candidate{result: vr, layerOrder: idx}
			}
		}
	}

	merged := make([]candidate, 0, len(bestByKey))
	for _, c := range bestByKey {
		merged = append(merged, c)
	}
	sort.Slice(merged, func(i, j int) bool {
		if merged[i].result.Score != merged[j].result.Score {
			return merged[i].result.Score > merged[j].result.Score
		}
		if merged[i].layerOrder != merged[j].layerOrder {
			return merged[i].layerOrder < merged[j].layerOrder
		}
		return merged[i].result.Node.ID.String() < merged[j].result.Node.ID.String()
	})

	limit := len(merged)
	if req.TopK > 0 && req.TopK < limit {
		limit = req.TopK
	}
	out := make([]ViewResult, limit)
	for i := 0; i < limit; i++ {
		out[i] = merged[i].result
	}
	return out, nil
}

// RetrieveBudgeted runs virtual view retrieval and packs ranked results into req.MaxTokens.
func (v *ViewHandle) RetrieveBudgeted(ctx context.Context, req RetrieveRequest) (*BudgetedViewRetrieveResult, error) {
	budget := req.MaxTokens
	counter := req.TokenCounter
	req.MaxTokens = 0
	req.TokenCounter = nil

	all, err := v.Retrieve(ctx, req)
	if err != nil {
		return nil, err
	}

	method := "char4_heuristic"
	if counter != nil {
		method = "custom"
	} else {
		counter = estimateTokens
	}
	if budget <= 0 {
		used := 0
		for _, r := range all {
			used += counter(resultTextForBudget(r.Node))
		}
		return &BudgetedViewRetrieveResult{
			Results:        all,
			TokenBudget:    0,
			TokensUsed:     used,
			CountingMethod: method,
		}, nil
	}

	packed := make([]ViewResult, 0, len(all))
	used := 0
	omitted := 0
	for _, r := range all {
		cost := counter(resultTextForBudget(r.Node))
		if cost < 1 {
			cost = 1
		}
		if used+cost > budget {
			omitted++
			continue
		}
		packed = append(packed, r)
		used += cost
	}
	return &BudgetedViewRetrieveResult{
		Results:        packed,
		TokenBudget:    budget,
		TokensUsed:     used,
		CountingMethod: method,
		OmittedCount:   omitted,
		Truncated:      omitted > 0,
	}, nil
}
