package store

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
)

// HTTPVectorConfig configures an external HTTP vector service adapter
// (such as a Qdrant/Milvus HTTP proxy or dedicated ANN sidecar) for ModeScaled.
type HTTPVectorConfig struct {
	Endpoint   string
	APIKey     string
	Collection string
	Timeout    time.Duration
	Client     *http.Client
}

// HTTPVectorIndex implements VectorIndex over a clean JSON HTTP contract.
type HTTPVectorIndex struct {
	endpoint   string
	apiKey     string
	collection string
	client     *http.Client
}

// NewHTTPVectorIndex validates cfg and builds an HTTPVectorIndex.
func NewHTTPVectorIndex(cfg HTTPVectorConfig) (*HTTPVectorIndex, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if endpoint == "" {
		return nil, fmt.Errorf("http vector endpoint is required")
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("invalid http vector endpoint %q", cfg.Endpoint)
	}
	httpClient := cfg.Client
	if httpClient == nil {
		timeout := cfg.Timeout
		if timeout <= 0 {
			timeout = 10 * time.Second
		}
		httpClient = &http.Client{Timeout: timeout}
	}
	collection := strings.TrimSpace(cfg.Collection)
	if collection == "" {
		collection = "contextdb"
	}
	return &HTTPVectorIndex{
		endpoint:   endpoint,
		apiKey:     strings.TrimSpace(cfg.APIKey),
		collection: collection,
		client:     httpClient,
	}, nil
}

type httpVectorIndexPayload struct {
	Collection string    `json:"collection"`
	ID         string    `json:"id"`
	Namespace  string    `json:"namespace"`
	NodeID     string    `json:"node_id,omitempty"`
	Vector     []float32 `json:"vector"`
	Text       string    `json:"text,omitempty"`
	ModelID    string    `json:"model_id,omitempty"`
}

type httpVectorSearchRequest struct {
	Collection string    `json:"collection"`
	Namespace  string    `json:"namespace"`
	Vector     []float32 `json:"vector"`
	TopK       int       `json:"top_k"`
	Labels     []string  `json:"labels,omitempty"`
	AsOf       string    `json:"as_of,omitempty"`
	KnownAt    string    `json:"known_at,omitempty"`
}

type httpVectorSearchHit struct {
	ID         string         `json:"id"`
	NodeID     string         `json:"node_id,omitempty"`
	Namespace  string         `json:"namespace,omitempty"`
	Score      float64        `json:"score"`
	Labels     []string       `json:"labels,omitempty"`
	Properties map[string]any `json:"properties,omitempty"`
}

type httpVectorSearchResponse struct {
	Results []httpVectorSearchHit `json:"results"`
}

// Index sends a vector entry to POST /v1/vectors/index.
func (v *HTTPVectorIndex) Index(ctx context.Context, entry core.VectorEntry) error {
	payload := httpVectorIndexPayload{
		Collection: v.collection,
		ID:         entry.ID.String(),
		Namespace:  entry.Namespace,
		Vector:     entry.Vector,
		Text:       entry.Text,
		ModelID:    entry.ModelID,
	}
	if entry.NodeID != nil {
		payload.NodeID = entry.NodeID.String()
	}
	return v.doJSON(ctx, http.MethodPost, "/v1/vectors/index", payload, nil)
}

// Delete removes a vector entry via DELETE /v1/vectors/{ns}/{id}.
func (v *HTTPVectorIndex) Delete(ctx context.Context, ns string, id uuid.UUID) error {
	path := fmt.Sprintf("/v1/vectors/%s/%s", url.PathEscape(ns), url.PathEscape(id.String()))
	return v.doJSON(ctx, http.MethodDelete, path, nil, nil)
}

// DeleteByNodeID removes all vector entries for a node via DELETE /v1/vectors/{ns}/by-node/{nodeID}.
func (v *HTTPVectorIndex) DeleteByNodeID(ctx context.Context, ns string, nodeID uuid.UUID) (int, error) {
	path := fmt.Sprintf("/v1/vectors/%s/by-node/%s", url.PathEscape(ns), url.PathEscape(nodeID.String()))
	var resp struct {
		Deleted int `json:"deleted"`
	}
	if err := v.doJSON(ctx, http.MethodDelete, path, nil, &resp); err != nil {
		return 0, err
	}
	return resp.Deleted, nil
}

// Search queries POST /v1/vectors/search and returns scored nodes ordered by descending score.
func (v *HTTPVectorIndex) Search(ctx context.Context, q VectorQuery) ([]core.ScoredNode, error) {
	topK := q.TopK
	if topK <= 0 {
		topK = 10
	}
	req := httpVectorSearchRequest{
		Collection: v.collection,
		Namespace:  q.Namespace,
		Vector:     q.Vector,
		TopK:       topK,
		Labels:     q.Labels,
	}
	if !q.AsOf.IsZero() {
		req.AsOf = q.AsOf.UTC().Format(time.RFC3339Nano)
	}
	if !q.KnownAt.IsZero() {
		req.KnownAt = q.KnownAt.UTC().Format(time.RFC3339Nano)
	}
	var resp httpVectorSearchResponse
	if err := v.doJSON(ctx, http.MethodPost, "/v1/vectors/search", req, &resp); err != nil {
		return nil, err
	}
	out := make([]core.ScoredNode, 0, len(resp.Results))
	for _, hit := range resp.Results {
		rawID := hit.NodeID
		if rawID == "" {
			rawID = hit.ID
		}
		parsedID, err := uuid.Parse(rawID)
		if err != nil {
			continue
		}
		ns := hit.Namespace
		if ns == "" {
			ns = q.Namespace
		}
		out = append(out, core.ScoredNode{
			Node: core.Node{
				ID:         parsedID,
				Namespace:  ns,
				Labels:     hit.Labels,
				Properties: hit.Properties,
			},
			Score:           hit.Score,
			SimilarityScore: hit.Score,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > topK {
		out = out[:topK]
	}
	return out, nil
}

func (v *HTTPVectorIndex) doJSON(ctx context.Context, method, path string, body any, out any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, v.endpoint+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if v.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+v.apiKey)
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return fmt.Errorf("http vector %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("read http vector response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("http vector %s %s returned %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	if out != nil && len(bytes.TrimSpace(respBytes)) > 0 {
		if err := json.Unmarshal(respBytes, out); err != nil {
			return fmt.Errorf("decode http vector response: %w", err)
		}
	}
	return nil
}
