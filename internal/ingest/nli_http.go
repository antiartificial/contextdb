package ingest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ContradictionClassifier scores P(contradiction) in [0,1] between two claims.
type ContradictionClassifier interface {
	ScoreContradiction(ctx context.Context, claimA, claimB string) (float64, error)
}

// HTTPContradictionClassifier calls an external NLI cross-encoder HTTP endpoint
// (for example a local DeBERTa/NLI microservice or Ollama/vLLM classifier).
type HTTPContradictionClassifier struct {
	Endpoint   string
	Model      string
	APIKey     string
	HTTPClient *http.Client
}

// ScoreContradiction posts {premise, hypothesis, model} and parses contradiction probability.
func (c *HTTPContradictionClassifier) ScoreContradiction(ctx context.Context, claimA, claimB string) (float64, error) {
	if c == nil || strings.TrimSpace(c.Endpoint) == "" {
		return 0, fmt.Errorf("nli classifier endpoint is empty")
	}
	payload := map[string]any{
		"premise":    claimA,
		"hypothesis": claimB,
	}
	if strings.TrimSpace(c.Model) != "" {
		payload["model"] = strings.TrimSpace(c.Model)
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(c.APIKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(c.APIKey))
	}
	hc := c.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, fmt.Errorf("nli http request: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return 0, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("nli http status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		ContradictionScore *float64           `json:"contradiction_score"`
		Score              *float64           `json:"score"`
		Scores             map[string]float64 `json:"scores"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return 0, fmt.Errorf("nli decode response: %w", err)
	}
	var score float64
	switch {
	case parsed.ContradictionScore != nil:
		score = *parsed.ContradictionScore
	case parsed.Score != nil:
		score = *parsed.Score
	case parsed.Scores != nil:
		score = parsed.Scores["contradiction"]
	default:
		return 0, fmt.Errorf("nli response missing contradiction score")
	}
	if score < 0 {
		score = 0
	}
	if score > 1 {
		score = 1
	}
	return score, nil
}
