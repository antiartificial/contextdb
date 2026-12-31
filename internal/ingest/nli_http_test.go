package ingest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	memstore "github.com/antiartificial/contextdb/internal/store/memory"
)

func TestHTTPContradictionClassifierWiredIntoConflictDetector(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"contradiction_score": 0.92})
	}))
	defer srv.Close()

	clf := &HTTPContradictionClassifier{
		Endpoint: srv.URL,
		Model:    "deberta-v3-nli",
		APIKey:   "nli-secret",
	}
	graph := memstore.NewGraphStore()
	det := NewConflictDetector(graph, nil).WithClassifier(clf)

	existing := core.Node{
		ID: uuid.New(), Namespace: "ops", Labels: []string{"Claim"},
		Properties: map[string]any{"text": "TLS 1.3 is required on all ingress routes"},
		Confidence: 0.9,
	}
	_ = graph.UpsertNode(context.Background(), existing)
	cand := core.Node{
		ID: uuid.New(), Namespace: "ops", Labels: []string{"Claim"},
		Properties: map[string]any{"text": "Plain HTTP is allowed on public ingress routes"},
		Confidence: 0.85,
	}
	res, err := det.Detect(context.Background(), cand, []core.ScoredNode{{Node: existing, SimilarityScore: 0.72}})
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if len(res.ConflictIDs) != 1 || res.ConflictIDs[0] != existing.ID {
		t.Fatalf("expected conflict with existing node, got %+v", res)
	}
	if gotAuth != "Bearer nli-secret" {
		t.Fatalf("expected bearer header propagation, got %q", gotAuth)
	}
}
