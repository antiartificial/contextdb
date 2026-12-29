package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/matryer/is"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/internal/observe"
	"github.com/antiartificial/contextdb/pkg/client"
)

func TestAdminBeliefDebuggerAPI(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()
	graph, _, _, _ := db.Stores()
	ns := "debugger-test"
	now := time.Now().UTC()
	source := core.DefaultSource(ns, "docs")
	is.NoErr(graph.UpsertSource(ctx, source))
	claimID := uuid.New()
	claim := core.Node{
		ID:        claimID,
		Namespace: ns,
		Labels:    []string{"Claim"},
		Properties: map[string]any{
			"text":      "contextdb has an admin debugger",
			"source_id": "docs",
		},
		Confidence: 0.84,
		ValidFrom:  now,
		TxTime:     now,
	}
	is.NoErr(graph.UpsertNode(ctx, claim))
	supportID := uuid.New()
	support := core.Node{
		ID:         supportID,
		Namespace:  ns,
		Labels:     []string{"Evidence"},
		Properties: map[string]any{"text": "the observe port serves /admin/"},
		Confidence: 0.9,
		ValidFrom:  now,
		TxTime:     now,
	}
	is.NoErr(graph.UpsertNode(ctx, support))
	is.NoErr(graph.UpsertEdge(ctx, core.Edge{
		ID:        uuid.New(),
		Namespace: ns,
		Src:       supportID,
		Dst:       claimID,
		Type:      core.EdgeSupports,
		ValidFrom: now,
		TxTime:    now,
	}))
	contradictID := uuid.New()
	contradict := core.Node{
		ID:         contradictID,
		Namespace:  ns,
		Labels:     []string{"Claim"},
		Properties: map[string]any{"text": "contextdb has no admin surface", "source_id": "chat"},
		Confidence: 0.31,
		ValidFrom:  now,
		TxTime:     now,
	}
	is.NoErr(graph.UpsertNode(ctx, contradict))
	is.NoErr(graph.UpsertEdge(ctx, core.Edge{
		ID:        uuid.New(),
		Namespace: ns,
		Src:       contradictID,
		Dst:       claimID,
		Type:      core.EdgeContradicts,
		Weight:    0.9,
		ValidFrom: now,
		TxTime:    now,
	}))
	nsHandle := db.Namespace(ns, namespace.ModeGeneral)
	_, err := nsHandle.ValidateClaim(ctx, claimID)
	is.NoErr(err)

	req := httptest.NewRequest(http.MethodGet, "/admin/api/belief?ns="+ns+"&id="+claimID.String(), nil)
	w := httptest.NewRecorder()
	New(db).ServeHTTP(w, req)

	is.Equal(w.Code, http.StatusOK)
	var audit observe.BeliefAudit
	is.NoErr(json.Unmarshal(w.Body.Bytes(), &audit))
	is.Equal(audit.Node.ID, claimID)
	is.True(audit.Source != nil)
	is.Equal(audit.Source.ExternalID, "docs")
	is.Equal(len(audit.Supporters), 1)
	is.Equal(audit.Supporters[0].Node.ID, supportID)
	is.Equal(len(audit.Contradictors), 1)

	var response adminBeliefAuditResponse
	is.NoErr(json.Unmarshal(w.Body.Bytes(), &response))
	is.Equal(response.Epistemics.NodeID, claimID.String())
	is.Equal(response.Epistemics.Source.ExternalID, "docs")
	is.True(response.Epistemics.Source.EffectiveCredibility > 0.5)
	is.Equal(response.Epistemics.Counts.Supporters, 1)
	is.Equal(response.Epistemics.Counts.Contradictors, 1)
	is.True(len(response.Epistemics.SourceTrustTimeline) > 0)
	is.True(len(response.Epistemics.ConfidenceTimeline) > 0)
	is.Equal(response.Epistemics.ContradictionPaths[0].OtherNodeID, contradictID.String())
	is.True(len(response.Epistemics.GraphContext) >= 2)
}

func TestAdminDashboardIncludesDebugger(t *testing.T) {
	is := is.New(t)
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	req := httptest.NewRequest(http.MethodGet, "/admin/", nil)
	w := httptest.NewRecorder()
	New(db).ServeHTTP(w, req)

	is.Equal(w.Code, http.StatusOK)
	body := w.Body.String()
	is.True(strings.Contains(body, `<div id="app"></div>`))
	is.True(strings.Contains(body, "/admin/assets/"))
	asset := regexp.MustCompile(`/admin/assets/[^"]+\.js`).FindString(body)
	is.True(asset != "")

	assetReq := httptest.NewRequest(http.MethodGet, asset, nil)
	assetW := httptest.NewRecorder()
	New(db).ServeHTTP(assetW, assetReq)
	is.Equal(assetW.Code, http.StatusOK)
	is.True(strings.Contains(assetW.Body.String(), "/admin/api/metrics"))
	is.True(strings.Contains(assetW.Body.String(), "/admin/api/ranking-eval"))
	is.True(strings.Contains(assetW.Body.String(), "/admin/api/search"))
	is.True(strings.Contains(assetW.Body.String(), "/admin/api/belief"))
	is.True(strings.Contains(assetW.Body.String(), "/admin/api/explain-rank"))
	is.True(strings.Contains(assetW.Body.String(), "Source Trust Timeline"))
	is.True(strings.Contains(assetW.Body.String(), "Contradiction Paths"))
	is.True(strings.Contains(assetW.Body.String(), "Graph & Source Context"))
	is.True(strings.Contains(assetW.Body.String(), "Ranking Evaluation"))
	is.True(strings.Contains(assetW.Body.String(), "Belief Debugger"))
	is.True(strings.Contains(assetW.Body.String(), "Explain Rank Compare"))
	is.True(strings.Contains(assetW.Body.String(), "Inspect top result"))
	is.True(strings.Contains(assetW.Body.String(), "Saved browser baseline"))
	is.True(strings.Contains(assetW.Body.String(), "contextdb.admin.ranking-baselines.v1"))
}

func TestAdminMetricsAPI(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()
	ns := db.Namespace("metrics-test", namespace.ModeGeneral)
	_, err := ns.Write(ctx, client.WriteRequest{
		Content:    "admin metrics should surface ingest and latency signals",
		SourceID:   "metrics-test",
		Labels:     []string{"Claim"},
		Vector:     []float32{1, 0, 0, 0, 0, 0, 0, 0},
		Confidence: 0.9,
	})
	is.NoErr(err)
	_, err = ns.Retrieve(ctx, client.RetrieveRequest{
		Text:   "metrics",
		Vector: []float32{1, 0, 0, 0, 0, 0, 0, 0},
		TopK:   1,
	})
	is.NoErr(err)

	req := httptest.NewRequest(http.MethodGet, "/admin/api/metrics", nil)
	w := httptest.NewRecorder()
	New(db).ServeHTTP(w, req)

	is.Equal(w.Code, http.StatusOK)
	var body adminMetricsSnapshot
	is.NoErr(json.Unmarshal(w.Body.Bytes(), &body))
	is.Equal(body.Mode, "embedded")
	is.Equal(body.Health.Status, "healthy")
	is.True(body.Ingest.Total >= 1)
	is.True(body.Ingest.Admitted >= 1)
	is.True(body.Ingest.AdmissionRate > 0)
	is.True(body.Retrieval.Total >= 1)
	is.True(len(body.Health.Signals) > 0)
}

func TestAdminRankingEvalAPI(t *testing.T) {
	is := is.New(t)
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	req := httptest.NewRequest(http.MethodGet, "/admin/api/ranking-eval?top_k=5", nil)
	w := httptest.NewRecorder()
	New(db).ServeHTTP(w, req)

	is.Equal(w.Code, http.StatusOK)
	var body adminRankingEvalReport
	is.NoErr(json.Unmarshal(w.Body.Bytes(), &body))
	is.Equal(body.SchemaVersion, 1)
	is.Equal(body.Corpus, "representative")
	is.Equal(body.TopK, 5)
	is.True(body.TotalQueries > 0)
	is.Equal(body.TotalQueries, len(body.Queries))
	is.True(body.PassedQueries > 0)
	is.True(body.MeanReciprocal > 0)
	is.True(len(body.Categories) > 0)
	is.True(len(body.Queries[0].TopResults) > 0)
}

func TestAdminRankingEvalAPIRejectsHugeTopK(t *testing.T) {
	is := is.New(t)
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	req := httptest.NewRequest(http.MethodGet, "/admin/api/ranking-eval?top_k=100", nil)
	w := httptest.NewRecorder()
	New(db).ServeHTTP(w, req)

	is.Equal(w.Code, http.StatusBadRequest)
}

func TestAdminRankingEvaluationContextInspectsFixtureResult(t *testing.T) {
	is := is.New(t)
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()
	handler := New(db)
	evalRequest := httptest.NewRequest(http.MethodGet, "/admin/api/ranking-eval?top_k=3", nil)
	evalResponse := httptest.NewRecorder()
	handler.ServeHTTP(evalResponse, evalRequest)
	is.Equal(evalResponse.Code, http.StatusOK)
	var report adminRankingEvalReport
	is.NoErr(json.Unmarshal(evalResponse.Body.Bytes(), &report))
	is.True(report.EvaluationID != "")
	is.True(len(report.Queries) > 0)
	is.True(len(report.Queries[0].TopResults) > 0)
	result := report.Queries[0].TopResults[0]
	inspectRequest := httptest.NewRequest(http.MethodGet, "/admin/api/belief?ns="+report.Queries[0].Namespace+"&id="+result.NodeID+"&evaluation_id="+report.EvaluationID, nil)
	inspectResponse := httptest.NewRecorder()
	handler.ServeHTTP(inspectResponse, inspectRequest)
	is.Equal(inspectResponse.Code, http.StatusOK)
	var audit adminBeliefAuditResponse
	is.NoErr(json.Unmarshal(inspectResponse.Body.Bytes(), &audit))
	is.Equal(audit.Node.ID.String(), result.NodeID)

	staleRequest := httptest.NewRequest(http.MethodGet, "/admin/api/belief?ns="+report.Queries[0].Namespace+"&id="+result.NodeID+"&evaluation_id=missing", nil)
	staleResponse := httptest.NewRecorder()
	handler.ServeHTTP(staleResponse, staleRequest)
	is.Equal(staleResponse.Code, http.StatusNotFound)

	isolationRequest := httptest.NewRequest(http.MethodGet, "/admin/api/belief?ns=wrong-namespace&id="+result.NodeID+"&evaluation_id="+report.EvaluationID, nil)
	isolationResponse := httptest.NewRecorder()
	handler.ServeHTTP(isolationResponse, isolationRequest)
	is.Equal(isolationResponse.Code, http.StatusNotFound)
}

func TestAdminSearchAPI(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()
	graph, _, _, _ := db.Stores()
	ns := "search-test"
	now := time.Now().UTC()
	matchID := uuid.New()
	is.NoErr(graph.UpsertNode(ctx, core.Node{
		ID:        matchID,
		Namespace: ns,
		Labels:    []string{"Claim"},
		Properties: map[string]any{
			"text":      "ranking manifests need bundle verification",
			"source_id": "release-notes",
		},
		Confidence: 0.91,
		ValidFrom:  now,
		TxTime:     now,
	}))
	is.NoErr(graph.UpsertNode(ctx, core.Node{
		ID:         uuid.New(),
		Namespace:  ns,
		Labels:     []string{"Claim"},
		Properties: map[string]any{"text": "unrelated node"},
		Confidence: 0.4,
		ValidFrom:  now,
		TxTime:     now.Add(-time.Minute),
	}))

	req := httptest.NewRequest(http.MethodGet, "/admin/api/search?ns="+ns+"&q=bundle&limit=5", nil)
	w := httptest.NewRecorder()
	New(db).ServeHTTP(w, req)

	is.Equal(w.Code, http.StatusOK)
	var body struct {
		Namespace string         `json:"namespace"`
		Count     int            `json:"count"`
		Results   []searchResult `json:"results"`
	}
	is.NoErr(json.Unmarshal(w.Body.Bytes(), &body))
	is.Equal(body.Namespace, ns)
	is.Equal(body.Count, 1)
	is.Equal(body.Results[0].ID, matchID)
	is.Equal(body.Results[0].MatchReason, "text")
}

func TestAdminExplainRankAPI(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()
	ns := db.Namespace("admin-rank-test", namespace.ModeGeneral)
	credible, err := ns.Write(ctx, client.WriteRequest{
		Content:    "release health requires passing docs builds",
		SourceID:   "runbook",
		Vector:     []float32{1, 0, 0, 0, 0, 0, 0, 0},
		Confidence: 0.95,
	})
	is.NoErr(err)
	uncertain, err := ns.Write(ctx, client.WriteRequest{
		Content:    "release health skips tests",
		SourceID:   "chat",
		Vector:     []float32{0, 1, 0, 0, 0, 0, 0, 0},
		Confidence: 0.2,
	})
	is.NoErr(err)
	body, err := json.Marshal(adminExplainRankRequest{
		Namespace:   "admin-rank-test",
		NodeID:      credible.NodeID.String(),
		OtherNodeID: uncertain.NodeID.String(),
		Vector:      []float32{1, 0, 0, 0, 0, 0, 0, 0},
	})
	is.NoErr(err)

	req := httptest.NewRequest(http.MethodPost, "/admin/api/explain-rank", bytes.NewReader(body))
	w := httptest.NewRecorder()
	New(db).ServeHTTP(w, req)

	is.Equal(w.Code, http.StatusOK)
	var explanation client.RankExplanation
	is.NoErr(json.Unmarshal(w.Body.Bytes(), &explanation))
	is.Equal(explanation.WinnerNodeID, credible.NodeID)
	is.Equal(explanation.Node.NodeID, credible.NodeID)
	is.Equal(explanation.Other.NodeID, uncertain.NodeID)
	is.True(explanation.Margin > 0)
	is.True(len(explanation.Factors) == 4)
	is.True(explanation.Summary != "")
}

func TestAdminBeliefDebuggerAPIRejectsBadRequest(t *testing.T) {
	is := is.New(t)
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	req := httptest.NewRequest(http.MethodGet, "/admin/api/belief?ns=debugger-test&id=not-a-uuid", nil)
	w := httptest.NewRecorder()
	New(db).ServeHTTP(w, req)

	is.Equal(w.Code, http.StatusBadRequest)
}

func TestAdminOperatorWorkflowsAndFeedback(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	ns := db.Namespace("ops-test", namespace.ModeGeneral)
	wRes, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Database failover runbook verified",
		SourceID:   "sre:docs",
		Confidence: 0.7,
	})
	is.NoErr(err)
	is.True(wRes.Admitted)

	handler := New(db)

	// Feedback action from debugger.
	fbBody, _ := json.Marshal(map[string]any{
		"namespace": "ops-test",
		"node_id":   wRes.NodeID.String(),
		"action":    "validate",
	})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/admin/api/feedback", bytes.NewReader(fbBody)))
	is.Equal(w.Code, http.StatusOK)

	// Review queue, acquisition candidates, and recovery pending all respond 200.
	for _, path := range []string{
		"/admin/api/review/queue?ns=ops-test",
		"/admin/api/acquisition/candidates?ns=ops-test",
		"/admin/api/recovery/pending?ns=ops-test",
	} {
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		is.Equal(w.Code, http.StatusOK)
	}
}
