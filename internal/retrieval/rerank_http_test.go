package retrieval_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/retrieval"
)

func TestHTTPRerankerReordersCandidatesAndPropagatesBearerAuth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer rerank-secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			Model     string   `json:"model"`
			Query     string   `json:"query"`
			Documents []string `json:"documents"`
			TopN      int      `json:"top_n"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []map[string]any{
				{"index": 2, "relevance_score": 0.98},
				{"index": 0, "relevance_score": 0.42},
			},
		})
	}))
	defer srv.Close()

	rr, err := retrieval.NewHTTPReranker(retrieval.HTTPRerankerConfig{
		Endpoint:   srv.URL,
		Model:      "rerank-v3.5",
		APIKey:     "rerank-secret",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	cands := []core.Node{
		{ID: uuid.New(), Properties: map[string]any{"text": "doc zero"}},
		{ID: uuid.New(), Properties: map[string]any{"text": "doc one"}},
		{ID: uuid.New(), Properties: map[string]any{"text": "doc two (best)"}},
	}
	out, err := rr.Rerank(context.Background(), "best doc", cands, 2)
	if err != nil || len(out) != 2 {
		t.Fatalf("Rerank failed: err=%v out=%+v", err, out)
	}
	if out[0].Node.ID != cands[2].ID || out[0].Score != 0.98 || out[0].RetrievalSource != "reranked" {
		t.Fatalf("unexpected top reranked result: %+v", out[0])
	}
}
