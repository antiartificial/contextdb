package retrieval

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/antiartificial/contextdb/internal/core"
)

// HTTPRerankerConfig configures a Cohere/Jina/Voyage/local-compatible HTTP reranker.
type HTTPRerankerConfig struct {
	Endpoint   string
	Model      string
	APIKey     string
	HTTPClient *http.Client
}

// HTTPReranker implements Reranker over a standard JSON rerank API
// (`{"model","query","documents","top_n"}` -> `{"results":[{"index","relevance_score"}]}`).
type HTTPReranker struct {
	cfg HTTPRerankerConfig
}

// NewHTTPReranker creates a pluggable second-stage HTTP reranker.
func NewHTTPReranker(cfg HTTPRerankerConfig) (*HTTPReranker, error) {
	cfg.Endpoint = strings.TrimSpace(cfg.Endpoint)
	if cfg.Endpoint == "" {
		return nil, fmt.Errorf("http reranker requires endpoint")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		cfg.Model = "rerank-v3.5"
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &HTTPReranker{cfg: cfg}, nil
}

func (r *HTTPReranker) Rerank(ctx context.Context, query string, candidates []core.Node, topK int) ([]core.ScoredNode, error) {
	if len(candidates) == 0 {
		return nil, nil
	}
	if topK <= 0 || topK > len(candidates) {
		topK = len(candidates)
	}
	docs := make([]string, len(candidates))
	for i, c := range candidates {
		docs[i] = core.NodeText(c)
	}
	body, err := json.Marshal(map[string]any{
		"model":     r.cfg.Model,
		"query":     query,
		"documents": docs,
		"top_n":     topK,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.cfg.Endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if r.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+r.cfg.APIKey)
	}

	resp, err := r.cfg.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("http rerank request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("http rerank status %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}

	var parsed struct {
		Results []struct {
			Index          int     `json:"index"`
			RelevanceScore float64 `json:"relevance_score"`
			Score          float64 `json:"score"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("decode http rerank response: %w", err)
	}

	seen := make(map[int]bool, len(parsed.Results))
	out := make([]core.ScoredNode, 0, topK)
	for _, item := range parsed.Results {
		if item.Index < 0 || item.Index >= len(candidates) || seen[item.Index] {
			continue
		}
		seen[item.Index] = true
		s := item.RelevanceScore
		if s == 0 && item.Score != 0 {
			s = item.Score
		}
		out = append(out, core.ScoredNode{
			Node:            candidates[item.Index],
			Score:           s,
			SimilarityScore: s,
			Breakdown:       core.ScoreBreakdown{Similarity: s},
			RetrievalSource: "reranked",
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > topK {
		out = out[:topK]
	}
	return out, nil
}
