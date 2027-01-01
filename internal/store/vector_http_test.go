package store_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store"
)

func TestHTTPVectorIndexRoundTrip(t *testing.T) {
	var mu sync.Mutex
	var indexed []map[string]any
	var deletedPaths []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer vec-secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mu.Lock()
		defer mu.Unlock()

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/vectors/index":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			indexed = append(indexed, body)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))

		case r.Method == http.MethodPost && r.URL.Path == "/v1/vectors/search":
			var results []map[string]any
			for i, item := range indexed {
				results = append(results, map[string]any{
					"id":        item["id"],
					"node_id":   item["node_id"],
					"namespace": item["namespace"],
					"score":     0.7 + float64(i)*0.15,
					"labels":    []string{"Belief"},
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"results": results})

		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v1/vectors/"):
			deletedPaths = append(deletedPaths, r.URL.Path)
			_ = json.NewEncoder(w).Encode(map[string]any{"deleted": 1})

		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	idx, err := store.NewHTTPVectorIndex(store.HTTPVectorConfig{
		Endpoint:   srv.URL,
		APIKey:     "vec-secret",
		Collection: "prod_vecs",
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	n1, n2 := uuid.New(), uuid.New()
	if err := idx.Index(ctx, core.VectorEntry{ID: uuid.New(), Namespace: "alpha", NodeID: &n1, Vector: []float32{1, 0}, Text: "first"}); err != nil {
		t.Fatal(err)
	}
	if err := idx.Index(ctx, core.VectorEntry{ID: uuid.New(), Namespace: "alpha", NodeID: &n2, Vector: []float32{0, 1}, Text: "second"}); err != nil {
		t.Fatal(err)
	}

	hits, err := idx.Search(ctx, store.VectorQuery{Namespace: "alpha", Vector: []float32{0, 1}, TopK: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 2 || hits[0].Node.ID != n2 || hits[1].Node.ID != n1 {
		t.Fatalf("expected descending score order [n2, n1], got %+v", hits)
	}

	if err := idx.Delete(ctx, "alpha", n1); err != nil {
		t.Fatal(err)
	}
	deleted, err := idx.DeleteByNodeID(ctx, "alpha", n2)
	if err != nil || deleted != 1 {
		t.Fatalf("DeleteByNodeID = %d, %v", deleted, err)
	}
	if len(deletedPaths) != 2 {
		t.Fatalf("expected 2 delete calls, got %v", deletedPaths)
	}
}

func TestHTTPVectorIndexValidation(t *testing.T) {
	if _, err := store.NewHTTPVectorIndex(store.HTTPVectorConfig{}); err == nil {
		t.Fatal("expected empty endpoint error")
	}
	if _, err := store.NewHTTPVectorIndex(store.HTTPVectorConfig{Endpoint: "ftp://bad"}); err == nil {
		t.Fatal("expected non-http scheme error")
	}
}
