package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/admin"
	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/pkg/client"
)

func TestAdminV2GraphExplorerDSLWorkbenchAndQuarantineTriage(t *testing.T) {
	ctx := context.Background()
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	ns := db.Namespace("acme/ops", namespace.ModeBeliefSystem)
	w1, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Primary region is us-east-1",
		SourceID:   "trusted-sre",
		Labels:     []string{"Claim"},
		Vector:     []float32{1, 0, 0, 0},
		Confidence: 0.9,
	})
	if err != nil {
		t.Fatal(err)
	}
	w2, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Primary region is not us-east-1",
		SourceID:   "bad-bot",
		Labels:     []string{"Claim"},
		Vector:     []float32{0, 1, 0, 0},
		Confidence: 0.4,
		SkipDedup:  true,
	})
	if err != nil || !w2.Admitted {
		t.Fatalf("w2 write err=%v res=%+v", err, w2)
	}
	_, _ = ns.RefuteClaim(ctx, w2.NodeID, "contradicts primary")

	// Add explicit contradicts and derived_from edges to verify clusters & chains.
	graph, _, _, _ := db.Stores()
	_ = graph.UpsertEdge(ctx, core.Edge{
		ID: uuid.New(), Namespace: "acme/ops", Src: w1.NodeID, Dst: w2.NodeID,
		Type: core.EdgeContradicts, Weight: 0.9, ValidFrom: time.Now(), TxTime: time.Now(),
	})
	_ = graph.UpsertEdge(ctx, core.Edge{
		ID: uuid.New(), Namespace: "acme/ops", Src: w2.NodeID, Dst: w1.NodeID,
		Type: core.EdgeDerivedFrom, Weight: 0.8, ValidFrom: time.Now(), TxTime: time.Now(),
	})

	handler := admin.NewWithTenant(db, func(context.Context) string { return "acme" })

	// 1. Graph explorer returns scoped nodes, edges, contradiction clusters, and derived chains.
	req := httptest.NewRequest(http.MethodGet, "/admin/api/graph?ns=ops", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("graph explorer status = %d body=%s", rec.Code, rec.Body.String())
	}
	var gOut map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &gOut)
	if gOut["namespace"] != "acme/ops" {
		t.Fatalf("expected tenant-scoped namespace acme/ops, got %v", gOut["namespace"])
	}
	if len(gOut["contradiction_clusters"].([]any)) == 0 {
		t.Fatalf("expected contradiction clusters, got %+v", gOut)
	}
	if len(gOut["derived_chains"].([]any)) == 0 {
		t.Fatalf("expected derived chains, got %+v", gOut)
	}

	// 2. DSL workbench runs Pipe query with max_tokens and counterfactual exclude_sources.
	dslBody, _ := json.Marshal(map[string]any{
		"namespace":       "ops",
		"query":           `search "Primary region" | top 5`,
		"max_tokens":      200,
		"exclude_sources": []string{"bad-bot"},
	})
	req = httptest.NewRequest(http.MethodPost, "/admin/api/dsl", bytes.NewReader(dslBody))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("dsl workbench status = %d body=%s", rec.Code, rec.Body.String())
	}
	var dOut map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &dOut)
	for _, raw := range dOut["results"].([]any) {
		item := raw.(map[string]any)
		if item["source_id"] == "bad-bot" {
			t.Fatalf("counterfactual exclude_sources failed to exclude bad-bot: %+v", item)
		}
	}

	// 3. Quarantine triage dry-run preview, execute, and rollback.
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"dry-run", map[string]any{"namespace": "ops", "min_refutations": 1, "max_credibility": 0.9, "execute": false}},
		{"execute", map[string]any{"namespace": "ops", "min_refutations": 1, "max_credibility": 0.9, "execute": true, "reason": "triage"}},
		{"rollback", map[string]any{"namespace": "ops", "source_id": "bad-bot", "rollback": true}},
	} {
		b, _ := json.Marshal(tc.body)
		req = httptest.NewRequest(http.MethodPost, "/admin/api/quarantine", bytes.NewReader(b))
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("quarantine %s status = %d body=%s", tc.name, rec.Code, rec.Body.String())
		}
	}
}
