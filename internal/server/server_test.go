package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/matryer/is"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/antiartificial/contextdb/internal/buildinfo"
	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/internal/server"
	"github.com/antiartificial/contextdb/internal/store/postgres"
	"github.com/antiartificial/contextdb/pkg/client"
)

func TestRESTServerRetractSourceAssertion(t *testing.T) {
	ctx := context.Background()
	db := client.MustOpen(client.Options{})
	defer db.Close()
	ns := db.Namespace("test:rest-retract", namespace.ModeGeneral)
	first, err := ns.Write(ctx, client.WriteRequest{Content: "Ledger invoice INV-8Q7A", SourceID: "ledger", Dedup: true})
	if err != nil {
		t.Fatal(err)
	}
	_, err = ns.Write(ctx, client.WriteRequest{Content: "Ledger invoice INV-8Q7A", SourceID: "audit", Dedup: true})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"source_id": "ledger", "reason": "corrected"})
	req := httptest.NewRequest(http.MethodPost, "/v1/namespaces/test:rest-retract/nodes/"+first.NodeID.String()+"/retract-source", bytes.NewReader(body))
	w := httptest.NewRecorder()
	server.NewRESTServer(db).Handler().ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("retract route: %d %s", w.Code, w.Body.String())
	}
	removed, err := ns.Retrieve(ctx, client.RetrieveRequest{Text: "INV-8Q7A", IncludeSourceIDs: []string{"ledger"}})
	if err != nil || len(removed) != 0 {
		t.Fatalf("retracted source: %v %+v", err, removed)
	}
	surviving, err := ns.Retrieve(ctx, client.RetrieveRequest{Text: "INV-8Q7A", IncludeSourceIDs: []string{"audit"}})
	if err != nil || len(surviving) != 1 {
		t.Fatalf("independent support: %v %+v", err, surviving)
	}
}

func startGRPCTestServer(t *testing.T, db *client.DB) string {
	t.Helper()

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	srv := grpc.NewServer(server.FormatGRPCCodec())
	server.NewGRPCService(db).Register(srv)

	go func() {
		if err := srv.Serve(lis); err != nil {
			t.Logf("gRPC test server stopped: %v", err)
		}
	}()
	t.Cleanup(func() { srv.GracefulStop() })

	return lis.Addr().String()
}

func freeTCPAddr(t *testing.T) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := lis.Addr().String()
	if err := lis.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

func TestServerStartPrebindsListenersAndStopReleasesThem(t *testing.T) {
	db := client.MustOpen(client.Options{})
	defer db.Close()

	grpcAddr, restAddr, observeAddr := freeTCPAddr(t), freeTCPAddr(t), freeTCPAddr(t)
	srv := server.New(db, db.Registry(), server.Config{
		GRPCAddr: grpcAddr, RESTAddr: restAddr, ObserveAddr: observeAddr,
	}, nil)
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Stop)

	deadline := time.Now().Add(time.Second)
	for {
		resp, err := http.Get("http://" + restAddr + "/v1/ping")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("ping status = %d", resp.StatusCode)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("REST server did not start: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	srv.Stop()
	for _, addr := range []string{grpcAddr, restAddr, observeAddr} {
		lis, err := net.Listen("tcp", addr)
		if err != nil {
			t.Fatalf("listener %s was not released: %v", addr, err)
		}
		_ = lis.Close()
	}
}

func TestServerStartReturnsPrebindErrorWithoutStartingOtherListeners(t *testing.T) {
	db := client.MustOpen(client.Options{})
	defer db.Close()

	grpcAddr := freeTCPAddr(t)
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	srv := server.New(db, nil, server.Config{
		GRPCAddr: grpcAddr, RESTAddr: occupied.Addr().String(),
	}, nil)
	if err := srv.Start(); err == nil {
		t.Fatal("Start succeeded with an occupied REST address")
	}

	lis, err := net.Listen("tcp", grpcAddr)
	if err != nil {
		t.Fatalf("gRPC listener was left bound after REST prebind failure: %v", err)
	}
	_ = lis.Close()
}

func TestRESTServer_Ping(t *testing.T) {
	is := is.New(t)

	db := client.MustOpen(client.Options{})
	defer db.Close()

	srv := server.NewRESTServer(db)
	handler := srv.Handler()

	req := httptest.NewRequest("GET", "/v1/ping", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	is.Equal(w.Code, http.StatusOK)
	var resp map[string]string
	is.NoErr(json.Unmarshal(w.Body.Bytes(), &resp))
	is.Equal(resp["status"], "ok")
}

func TestRESTServer_Introspection(t *testing.T) {
	is := is.New(t)

	db := client.MustOpen(client.Options{})
	defer db.Close()

	srv := server.NewRESTServer(db)
	handler := srv.Handler()

	for _, path := range []string{"/v1/version", "/v1/features", "/v1/migrations"} {
		req := httptest.NewRequest("GET", path, nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		is.Equal(w.Code, http.StatusOK)
		var resp map[string]any
		is.NoErr(json.Unmarshal(w.Body.Bytes(), &resp))
		is.Equal(resp["version"], buildinfo.Version)
	}

	req := httptest.NewRequest("GET", "/v1/version", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	var versionResp map[string]any
	is.NoErr(json.Unmarshal(w.Body.Bytes(), &versionResp))
	is.Equal(versionResp["api_version"], "v1")
	wantMigrations := len(postgres.AvailableMigrations())
	is.Equal(versionResp["latest_migration"], float64(wantMigrations))
	features := versionResp["features"].([]any)
	is.True(len(features) > 0)
	migrations := versionResp["migrations"].([]any)
	is.Equal(len(migrations), wantMigrations)
}

func TestRESTServer_WriteAndRetrieve(t *testing.T) {
	is := is.New(t)

	db := client.MustOpen(client.Options{})
	defer db.Close()

	srv := server.NewRESTServer(db)
	handler := srv.Handler()

	// Write
	writeBody, _ := json.Marshal(map[string]any{
		"mode":       "belief_system",
		"content":    "Go uses goroutines for concurrency",
		"source_id":  "moderator:alice",
		"labels":     []string{"Claim"},
		"vector":     []float32{0.9, 0.1, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0},
		"confidence": 0.95,
	})
	req := httptest.NewRequest("POST", "/v1/namespaces/channel:general/write", bytes.NewReader(writeBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	is.Equal(w.Code, http.StatusOK)
	var writeResp map[string]any
	is.NoErr(json.Unmarshal(w.Body.Bytes(), &writeResp))
	is.Equal(writeResp["admitted"], true)
	nodeID := writeResp["node_id"].(string)

	writeOtherBody, _ := json.Marshal(map[string]any{
		"mode":       "belief_system",
		"content":    "Go concurrency uses only operating system threads",
		"source_id":  "chat:uncertain",
		"labels":     []string{"Claim"},
		"vector":     []float32{0.1, 0.9, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0},
		"confidence": 0.2,
	})
	reqOther := httptest.NewRequest("POST", "/v1/namespaces/channel:general/write", bytes.NewReader(writeOtherBody))
	reqOther.Header.Set("Content-Type", "application/json")
	wOther := httptest.NewRecorder()
	handler.ServeHTTP(wOther, reqOther)
	is.Equal(wOther.Code, http.StatusOK)
	var writeOtherResp map[string]any
	is.NoErr(json.Unmarshal(wOther.Body.Bytes(), &writeOtherResp))
	otherNodeID := writeOtherResp["node_id"].(string)
	graph, _, _, _ := db.Stores()
	supportUUID := uuid.New()
	nodeUUID, err := uuid.Parse(nodeID)
	is.NoErr(err)
	is.NoErr(graph.UpsertNode(context.Background(), core.Node{
		ID:         supportUUID,
		Namespace:  "channel:general",
		Properties: map[string]any{"text": "Runbook confirms goroutine concurrency", "source_id": "docs"},
		Confidence: 0.9,
		ValidFrom:  time.Now().Add(time.Hour),
		TxTime:     time.Now(),
	}))
	is.NoErr(graph.UpsertEdge(context.Background(), core.Edge{
		ID:        uuid.New(),
		Namespace: "channel:general",
		Src:       supportUUID,
		Dst:       nodeUUID,
		Type:      core.EdgeSupports,
		Weight:    0.8,
	}))

	// Retrieve
	retrieveBody, _ := json.Marshal(map[string]any{
		"vector": []float32{0.9, 0.1, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0},
		"top_k":  5,
	})
	req2 := httptest.NewRequest("POST", "/v1/namespaces/channel:general/retrieve", bytes.NewReader(retrieveBody))
	req2.Header.Set("Content-Type", "application/json")
	w2 := httptest.NewRecorder()
	handler.ServeHTTP(w2, req2)

	is.Equal(w2.Code, http.StatusOK)
	var retrieveResp map[string]any
	is.NoErr(json.Unmarshal(w2.Body.Bytes(), &retrieveResp))
	results := retrieveResp["results"].([]any)
	is.True(len(results) > 0)
	first := results[0].(map[string]any)
	breakdown := first["score_breakdown"].(map[string]any)
	is.True(breakdown["similarity"].(float64) > 0)

	explainRankBody, _ := json.Marshal(map[string]any{
		"mode":          "belief_system",
		"node_id":       nodeID,
		"other_node_id": otherNodeID,
		"vector":        []float32{0.9, 0.1, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0},
	})
	reqRank := httptest.NewRequest("POST", "/v1/namespaces/channel:general/rank/explain", bytes.NewReader(explainRankBody))
	reqRank.Header.Set("Content-Type", "application/json")
	wRank := httptest.NewRecorder()
	handler.ServeHTTP(wRank, reqRank)
	is.Equal(wRank.Code, http.StatusOK)
	var rankResp map[string]any
	is.NoErr(json.Unmarshal(wRank.Body.Bytes(), &rankResp))
	is.Equal(rankResp["winner_node_id"], nodeID)
	is.True(rankResp["summary"].(string) != "")
	is.True(len(rankResp["factors"].([]any)) == 4)
	nodeRank := rankResp["node"].(map[string]any)
	evidence := nodeRank["evidence"].(map[string]any)
	is.Equal(evidence["support_count"], float64(1))

	feedbackBody, _ := json.Marshal(map[string]any{"reason": "verified externally"})
	req3 := httptest.NewRequest("POST", "/v1/namespaces/channel:general/nodes/"+nodeID+"/validate", bytes.NewReader(feedbackBody))
	req3.Header.Set("Content-Type", "application/json")
	w3 := httptest.NewRecorder()
	handler.ServeHTTP(w3, req3)

	is.Equal(w3.Code, http.StatusOK)
	var feedbackResp map[string]any
	is.NoErr(json.Unmarshal(w3.Body.Bytes(), &feedbackResp))
	is.Equal(feedbackResp["action"], "validated")
	is.True(feedbackResp["source_credibility"].(float64) > 0.5)

	reqEvents := httptest.NewRequest("GET", "/v1/namespaces/channel:general/feedback/events", nil)
	wEvents := httptest.NewRecorder()
	handler.ServeHTTP(wEvents, reqEvents)

	is.Equal(wEvents.Code, http.StatusOK)
	var eventsResp map[string]any
	is.NoErr(json.Unmarshal(wEvents.Body.Bytes(), &eventsResp))
	events := eventsResp["events"].([]any)
	is.Equal(len(events), 1)
	event := events[0].(map[string]any)
	is.Equal(event["node_id"], nodeID)
	is.Equal(event["action"], "validated")
	is.Equal(event["source_id"], "moderator:alice")

	reqTrust := httptest.NewRequest("GET", "/v1/namespaces/channel:general/sources/moderator:alice/trust", nil)
	wTrust := httptest.NewRecorder()
	handler.ServeHTTP(wTrust, reqTrust)

	is.Equal(wTrust.Code, http.StatusOK)
	var trustResp map[string]any
	is.NoErr(json.Unmarshal(wTrust.Body.Bytes(), &trustResp))
	is.Equal(trustResp["source_id"], "moderator:alice")
	points := trustResp["points"].([]any)
	is.Equal(len(points), 1)
	point := points[0].(map[string]any)
	is.Equal(point["action"], "validated")
	is.True(point["source_credibility"].(float64) > 0.5)

	reqQueue := httptest.NewRequest("GET", "/v1/namespaces/channel:general/review/queue?low_confidence_threshold=0.99", nil)
	wQueue := httptest.NewRecorder()
	handler.ServeHTTP(wQueue, reqQueue)

	is.Equal(wQueue.Code, http.StatusOK)
	var queueResp map[string]any
	is.NoErr(json.Unmarshal(wQueue.Body.Bytes(), &queueResp))
	items := queueResp["items"].([]any)
	is.True(len(items) > 0)
	queueItem := items[0].(map[string]any)
	is.True(queueItem["type"] != "")
	reviewID := queueItem["id"].(string)

	decisionBody, _ := json.Marshal(map[string]any{
		"review_id": reviewID,
		"status":    "assigned",
		"owner":     "alice",
		"decision":  "needs_evidence",
		"note":      "check logs",
	})
	reqDecision := httptest.NewRequest("POST", "/v1/namespaces/channel:general/review/decisions", bytes.NewReader(decisionBody))
	reqDecision.Header.Set("Content-Type", "application/json")
	wDecision := httptest.NewRecorder()
	handler.ServeHTTP(wDecision, reqDecision)
	is.Equal(wDecision.Code, http.StatusOK)
	var decisionResp map[string]any
	is.NoErr(json.Unmarshal(wDecision.Body.Bytes(), &decisionResp))
	is.Equal(decisionResp["review_id"], reviewID)
	is.Equal(decisionResp["status"], "assigned")

	reqDecisions := httptest.NewRequest("GET", "/v1/namespaces/channel:general/review/decisions", nil)
	wDecisions := httptest.NewRecorder()
	handler.ServeHTTP(wDecisions, reqDecisions)
	is.Equal(wDecisions.Code, http.StatusOK)
	var decisionsResp map[string]any
	is.NoErr(json.Unmarshal(wDecisions.Body.Bytes(), &decisionsResp))
	decisions := decisionsResp["decisions"].([]any)
	is.Equal(len(decisions), 1)
	is.Equal(decisions[0].(map[string]any)["owner"], "alice")

	reqFilteredQueue := httptest.NewRequest("GET", "/v1/namespaces/channel:general/review/queue?low_confidence_threshold=0.99&type="+queueItem["type"].(string)+"&status=assigned&owner=alice", nil)
	wFilteredQueue := httptest.NewRecorder()
	handler.ServeHTTP(wFilteredQueue, reqFilteredQueue)
	is.Equal(wFilteredQueue.Code, http.StatusOK)
	var filteredQueueResp map[string]any
	is.NoErr(json.Unmarshal(wFilteredQueue.Body.Bytes(), &filteredQueueResp))
	filteredItems := filteredQueueResp["items"].([]any)
	is.Equal(len(filteredItems), 1)
	is.Equal(filteredItems[0].(map[string]any)["id"], reviewID)

	time.Sleep(5 * time.Millisecond)
	reqEscalations := httptest.NewRequest("GET", "/v1/namespaces/channel:general/review/escalations?low_confidence_threshold=0.99&status=assigned&owner=alice&escalation_after_hours=0.000000001", nil)
	wEscalations := httptest.NewRecorder()
	handler.ServeHTTP(wEscalations, reqEscalations)
	is.Equal(wEscalations.Code, http.StatusOK)
	var escalationsResp map[string]any
	is.NoErr(json.Unmarshal(wEscalations.Body.Bytes(), &escalationsResp))
	digest := escalationsResp["digest"].(map[string]any)
	is.Equal(digest["total_escalated"], float64(1))
	groups := digest["groups"].([]any)
	is.Equal(len(groups), 1)
	group := groups[0].(map[string]any)
	is.Equal(group["owner"], "alice")
	is.Equal(group["count"], float64(1))
	is.Equal(group["escalation_level"], "review_overdue")

	refuteBody, _ := json.Marshal(map[string]any{"reason": "audit contradicted source"})
	reqRefute := httptest.NewRequest("POST", "/v1/namespaces/channel:general/nodes/"+nodeID+"/refute", bytes.NewReader(refuteBody))
	reqRefute.Header.Set("Content-Type", "application/json")
	wRefute := httptest.NewRecorder()
	handler.ServeHTTP(wRefute, reqRefute)
	is.Equal(wRefute.Code, http.StatusOK)

	reqAnomalyQueue := httptest.NewRequest("GET", "/v1/namespaces/channel:general/review/queue?source_trust_drop_threshold=0.1&type=source_trust_anomaly&source_id=moderator:alice", nil)
	wAnomalyQueue := httptest.NewRecorder()
	handler.ServeHTTP(wAnomalyQueue, reqAnomalyQueue)
	is.Equal(wAnomalyQueue.Code, http.StatusOK)
	var anomalyQueueResp map[string]any
	is.NoErr(json.Unmarshal(wAnomalyQueue.Body.Bytes(), &anomalyQueueResp))
	anomalyItems := anomalyQueueResp["items"].([]any)
	foundAnomaly := false
	for _, raw := range anomalyItems {
		item := raw.(map[string]any)
		if item["type"] == "source_trust_anomaly" {
			foundAnomaly = true
			is.Equal(item["source_id"], "moderator:alice")
		}
	}
	is.True(foundAnomaly)

	req4 := httptest.NewRequest("GET", "/v1/namespaces/channel:general/nodes/"+nodeID+"/narrative", nil)
	w4 := httptest.NewRecorder()
	handler.ServeHTTP(w4, req4)

	is.Equal(w4.Code, http.StatusOK)
	var narrativeResp map[string]any
	is.NoErr(json.Unmarshal(w4.Body.Bytes(), &narrativeResp))
	is.True(narrativeResp["summary"].(string) != "")

	gapBody, _ := json.Marshal(map[string]any{"max_gaps": 2})
	req5 := httptest.NewRequest("POST", "/v1/namespaces/channel:general/gaps", bytes.NewReader(gapBody))
	req5.Header.Set("Content-Type", "application/json")
	w5 := httptest.NewRecorder()
	handler.ServeHTTP(w5, req5)

	is.Equal(w5.Code, http.StatusOK)
	var gapResp map[string]any
	is.NoErr(json.Unmarshal(w5.Body.Bytes(), &gapResp))
	is.Equal(gapResp["total_nodes"], float64(2))

	planBody, _ := json.Marshal(map[string]any{"budget": 3})
	reqPlan := httptest.NewRequest("POST", "/v1/namespaces/channel:general/acquisition/plan", bytes.NewReader(planBody))
	reqPlan.Header.Set("Content-Type", "application/json")
	wPlan := httptest.NewRecorder()
	handler.ServeHTTP(wPlan, reqPlan)
	is.Equal(wPlan.Code, http.StatusOK)
	var planResp map[string]any
	is.NoErr(json.Unmarshal(wPlan.Body.Bytes(), &planResp))
	planTasks := planResp["tasks"].([]any)
	is.True(len(planTasks) > 0)
	is.True(planTasks[0].(map[string]any)["prompt"].(string) != "")

	executeBody, _ := json.Marshal(map[string]any{
		"budget":             1,
		"allowed_source_ids": []string{"docs/runbook"},
		"connectors": []map[string]any{
			{
				"id":                 "docs-search",
				"type":               "search",
				"endpoint":           "https://search.example.invalid/acquire",
				"allowed_source_ids": []string{"docs/runbook"},
				"default_labels":     []string{"acquired"},
			},
		},
	})
	reqExecute := httptest.NewRequest("POST", "/v1/namespaces/channel:general/acquisition/execute", bytes.NewReader(executeBody))
	reqExecute.Header.Set("Content-Type", "application/json")
	wExecute := httptest.NewRecorder()
	handler.ServeHTTP(wExecute, reqExecute)
	is.Equal(wExecute.Code, http.StatusOK)
	var executeResp map[string]any
	is.NoErr(json.Unmarshal(wExecute.Body.Bytes(), &executeResp))
	is.Equal(executeResp["dry_run"], true)
	runs := executeResp["runs"].([]any)
	is.Equal(runs[0].(map[string]any)["connector_type"], "search")
	is.Equal(runs[0].(map[string]any)["status"], "planned")
}

func TestRESTServer_InvalidFeedbackNodeIDReturnsBadRequest(t *testing.T) {
	is := is.New(t)

	db := client.MustOpen(client.Options{})
	defer db.Close()

	srv := server.NewRESTServer(db)
	handler := srv.Handler()

	feedbackBody, _ := json.Marshal(map[string]any{"reason": "bad id"})
	req := httptest.NewRequest("POST", "/v1/namespaces/channel:general/nodes/not-a-uuid/validate", bytes.NewReader(feedbackBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	is.Equal(w.Code, http.StatusBadRequest)
}

func TestGRPCService_WriteRetrieveFeedbackContract(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()

	db := client.MustOpen(client.Options{})
	defer db.Close()

	addr := startGRPCTestServer(t, db)
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.ForceCodec(server.GRPCCodec{})),
	)
	is.NoErr(err)
	defer conn.Close()

	var writeResp server.GRPCWriteResponse
	err = conn.Invoke(ctx, "/contextdb.v1.ContextDB/Write", &server.GRPCWriteRequest{
		Namespace:     "grpc-contract",
		NamespaceMode: "general",
		Content:       "gRPC contract returns score breakdown",
		SourceID:      "docs",
		Labels:        []string{"Fact"},
		Vector:        []float32{0.9, 0.1, 0.0, 0.0},
		Confidence:    0.7,
	}, &writeResp)
	is.NoErr(err)
	is.True(writeResp.Admitted)
	is.True(writeResp.NodeID != "")

	var retrieveResp server.GRPCRetrieveResponse
	err = conn.Invoke(ctx, "/contextdb.v1.ContextDB/Retrieve", &server.GRPCRetrieveRequest{
		Namespace: "grpc-contract",
		Vector:    []float32{0.9, 0.1, 0.0, 0.0},
		TopK:      3,
	}, &retrieveResp)
	is.NoErr(err)
	is.True(len(retrieveResp.Results) > 0)
	is.Equal(retrieveResp.Results[0].ID, writeResp.NodeID)
	is.True(retrieveResp.Results[0].Score > 0)
	is.True(retrieveResp.Results[0].ScoreBreakdown.Similarity > 0)

	var feedbackResp server.GRPCFeedbackResponse
	err = conn.Invoke(ctx, "/contextdb.v1.ContextDB/ValidateClaim", &server.GRPCFeedbackRequest{
		Namespace:     "grpc-contract",
		NamespaceMode: "general",
		NodeID:        writeResp.NodeID,
		Reason:        "verified through gRPC contract test",
	}, &feedbackResp)
	is.NoErr(err)
	is.Equal(feedbackResp.Action, "validated")
	is.Equal(feedbackResp.NodeID, writeResp.NodeID)
	is.Equal(feedbackResp.SourceID, "docs")
	is.True(feedbackResp.SourceCredibility > 0.5)
}

func TestGraphQLServer_SearchResolvesNodesAndSources(t *testing.T) {
	is := is.New(t)

	db := client.MustOpen(client.Options{})
	defer db.Close()

	srv := server.NewRESTServer(db)
	handler := srv.Handler()

	writeBody, _ := json.Marshal(map[string]any{
		"content":   "Go uses goroutines for concurrency",
		"source_id": "docs",
		"labels":    []string{"Fact"},
	})
	req := httptest.NewRequest("POST", "/v1/namespaces/graphql-test/write", bytes.NewReader(writeBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	is.Equal(w.Code, http.StatusOK)
	var writeResp map[string]any
	is.NoErr(json.Unmarshal(w.Body.Bytes(), &writeResp))
	nodeID := writeResp["node_id"].(string)

	writeOtherBody, _ := json.Marshal(map[string]any{
		"content":    "Go uses only operating system threads",
		"source_id":  "chat",
		"labels":     []string{"Fact"},
		"confidence": 0.2,
	})
	req = httptest.NewRequest("POST", "/v1/namespaces/graphql-test/write", bytes.NewReader(writeOtherBody))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	is.Equal(w.Code, http.StatusOK)
	var writeOtherResp map[string]any
	is.NoErr(json.Unmarshal(w.Body.Bytes(), &writeOtherResp))
	otherNodeID := writeOtherResp["node_id"].(string)
	graph, _, _, _ := db.Stores()
	supportUUID := uuid.New()
	nodeUUID, err := uuid.Parse(nodeID)
	is.NoErr(err)
	is.NoErr(graph.UpsertNode(context.Background(), core.Node{
		ID:         supportUUID,
		Namespace:  "graphql-test",
		Properties: map[string]any{"text": "Docs confirm goroutines are the Go concurrency primitive", "source_id": "docs"},
		Confidence: 0.9,
		ValidFrom:  time.Now().Add(time.Hour),
		TxTime:     time.Now(),
	}))
	is.NoErr(graph.UpsertEdge(context.Background(), core.Edge{
		ID:        uuid.New(),
		Namespace: "graphql-test",
		Src:       supportUUID,
		Dst:       nodeUUID,
		Type:      core.EdgeSupports,
		Weight:    0.8,
	}))

	queryBody, _ := json.Marshal(map[string]any{
		"query": `{
			search(namespace: "graphql-test", query: "goroutines", limit: 5) {
				totalCount
				nodes {
					id
					content
					score
					scoreBreakdown { similarity }
					sources { name effectiveCredibility }
				}
			}
		}`,
	})
	req = httptest.NewRequest("POST", "/graphql", bytes.NewReader(queryBody))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	is.Equal(w.Code, http.StatusOK)
	var resp map[string]any
	is.NoErr(json.Unmarshal(w.Body.Bytes(), &resp))
	if errs, ok := resp["errors"].([]any); ok && len(errs) > 0 {
		t.Fatalf("graphql errors: %v", errs)
	}
	data := resp["data"].(map[string]any)
	search := data["search"].(map[string]any)
	is.Equal(search["totalCount"], float64(1))
	nodes := search["nodes"].([]any)
	node := nodes[0].(map[string]any)
	is.Equal(node["content"], "Go uses goroutines for concurrency")
	sources := node["sources"].([]any)
	is.Equal(sources[0].(map[string]any)["name"], "docs")

	mutationBody, _ := json.Marshal(map[string]any{
		"query": `mutation($id: ID!) {
			validateClaim(namespace: "graphql-test", nodeId: $id) {
				nodeId
				action
				confidence
				sourceCredibility
			}
		}`,
		"variables": map[string]any{"id": nodeID},
	})
	req = httptest.NewRequest("POST", "/graphql", bytes.NewReader(mutationBody))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	is.Equal(w.Code, http.StatusOK)
	resp = map[string]any{}
	is.NoErr(json.Unmarshal(w.Body.Bytes(), &resp))
	if errs, ok := resp["errors"].([]any); ok && len(errs) > 0 {
		t.Fatalf("graphql mutation errors: %v", errs)
	}
	mutationData := resp["data"].(map[string]any)
	feedback := mutationData["validateClaim"].(map[string]any)
	is.Equal(feedback["action"], "validated")
	is.True(feedback["sourceCredibility"].(float64) > 0.5)

	reviewID := "low_confidence:" + nodeID
	reviewMutationBody, _ := json.Marshal(map[string]any{
		"query": `mutation($reviewID: ID!) {
			recordReviewDecision(
				namespace: "graphql-test"
				reviewId: $reviewID
				status: "assigned"
				owner: "alice"
				decision: "needs_evidence"
				note: "check source"
			) {
				reviewId
				status
				owner
				decision
			}
		}`,
		"variables": map[string]any{"reviewID": reviewID},
	})
	req = httptest.NewRequest("POST", "/graphql", bytes.NewReader(reviewMutationBody))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	is.Equal(w.Code, http.StatusOK)
	resp = map[string]any{}
	is.NoErr(json.Unmarshal(w.Body.Bytes(), &resp))
	if errs, ok := resp["errors"].([]any); ok && len(errs) > 0 {
		t.Fatalf("graphql review mutation errors: %v", errs)
	}
	reviewMutation := resp["data"].(map[string]any)["recordReviewDecision"].(map[string]any)
	is.Equal(reviewMutation["reviewId"], reviewID)
	is.Equal(reviewMutation["status"], "assigned")

	refuteMutationBody, _ := json.Marshal(map[string]any{
		"query": `mutation($id: ID!) {
			refuteClaim(namespace: "graphql-test", nodeId: $id, reason: "audit contradicted source") {
				action
				sourceCredibility
			}
		}`,
		"variables": map[string]any{"id": nodeID},
	})
	req = httptest.NewRequest("POST", "/graphql", bytes.NewReader(refuteMutationBody))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	is.Equal(w.Code, http.StatusOK)
	resp = map[string]any{}
	is.NoErr(json.Unmarshal(w.Body.Bytes(), &resp))
	if errs, ok := resp["errors"].([]any); ok && len(errs) > 0 {
		t.Fatalf("graphql refute mutation errors: %v", errs)
	}
	refuteMutation := resp["data"].(map[string]any)["refuteClaim"].(map[string]any)
	is.Equal(refuteMutation["action"], "refuted")

	time.Sleep(5 * time.Millisecond)
	queryBody, _ = json.Marshal(map[string]any{
		"query": `query($id: ID!, $otherID: ID!) {
			narrative(namespace: "graphql-test", nodeId: $id) {
				summary
				claim { text }
			}
			knowledgeGaps(namespace: "graphql-test", maxGaps: 2) {
				totalNodes
				gapsDetected
			}
			acquisitionPlan(namespace: "graphql-test", budget: 3) {
				totalNodes
				tasks { type prompt }
			}
			feedbackEvents(namespace: "graphql-test") {
				nodeId
				action
				sourceId
				sourceCredibility
			}
			sourceTrustTimeline(namespace: "graphql-test", sourceId: "docs") {
				nodeId
				action
				sourceCredibility
			}
			explainRank(namespace: "graphql-test", nodeId: $id, otherNodeId: $otherID) {
				winnerNodeId
				summary
				node { evidence { supportCount links { nodeId edgeWeight } } }
				factors { factor delta }
			}
			reviewQueue(namespace: "graphql-test", lowConfidenceThreshold: 0.99, sourceTrustDropThreshold: 0.1) {
				id
				type
				nodeId
				sourceId
				action
				status
				owner
				suggestedAction
			}
			assignedReviews: reviewQueue(namespace: "graphql-test", lowConfidenceThreshold: 0.99, types: ["low_confidence"], status: "assigned", owner: "alice") {
				id
				type
				status
				owner
			}
			reviewEscalationDigest(namespace: "graphql-test", lowConfidenceThreshold: 0.99, status: "assigned", owner: "alice", escalationAfterHours: 0.000000001) {
				totalEscalated
				groups {
					owner
					type
					escalationLevel
					count
					reviewIds
				}
			}
			sourceAnomalies: reviewQueue(namespace: "graphql-test", sourceTrustDropThreshold: 0.1, types: ["source_trust_anomaly"], sourceId: "docs") {
				id
				type
				sourceId
				action
			}
			reviewDecisions(namespace: "graphql-test") {
				reviewId
				status
				owner
				decision
			}
		}`,
		"variables": map[string]any{"id": nodeID, "otherID": otherNodeID},
	})
	req = httptest.NewRequest("POST", "/graphql", bytes.NewReader(queryBody))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	is.Equal(w.Code, http.StatusOK)
	resp = map[string]any{}
	is.NoErr(json.Unmarshal(w.Body.Bytes(), &resp))
	if errs, ok := resp["errors"].([]any); ok && len(errs) > 0 {
		t.Fatalf("graphql narrative/gaps errors: %v", errs)
	}
	data = resp["data"].(map[string]any)
	narrative := data["narrative"].(map[string]any)
	is.Equal(narrative["claim"].(map[string]any)["text"], "Go uses goroutines for concurrency")
	gaps := data["knowledgeGaps"].(map[string]any)
	is.Equal(gaps["totalNodes"], float64(2))
	plan := data["acquisitionPlan"].(map[string]any)
	is.Equal(plan["totalNodes"], float64(2))
	is.True(len(plan["tasks"].([]any)) > 0)
	events := data["feedbackEvents"].([]any)
	is.Equal(len(events), 2)
	event := events[0].(map[string]any)
	is.Equal(event["nodeId"], nodeID)
	is.Equal(event["action"], "validated")
	is.Equal(event["sourceId"], "docs")
	points := data["sourceTrustTimeline"].([]any)
	is.Equal(len(points), 2)
	point := points[0].(map[string]any)
	is.Equal(point["nodeId"], nodeID)
	is.Equal(point["action"], "validated")
	is.True(point["sourceCredibility"].(float64) > 0.5)
	rank := data["explainRank"].(map[string]any)
	is.True(rank["winnerNodeId"].(string) != "")
	is.True(rank["summary"].(string) != "")
	is.True(len(rank["factors"].([]any)) == 4)
	rankNode := rank["node"].(map[string]any)
	rankEvidence := rankNode["evidence"].(map[string]any)
	is.Equal(rankEvidence["supportCount"], float64(1))
	queue := data["reviewQueue"].([]any)
	is.True(len(queue) > 0)
	var queueItem map[string]any
	for _, raw := range queue {
		candidate := raw.(map[string]any)
		if candidate["id"] == reviewID {
			queueItem = candidate
			break
		}
	}
	is.True(queueItem != nil)
	is.True(queueItem["type"] != "")
	is.Equal(queueItem["id"], reviewID)
	is.Equal(queueItem["status"], "assigned")
	is.Equal(queueItem["owner"], "alice")
	assignedReviews := data["assignedReviews"].([]any)
	is.Equal(len(assignedReviews), 1)
	assignedReview := assignedReviews[0].(map[string]any)
	is.Equal(assignedReview["id"], reviewID)
	is.Equal(assignedReview["status"], "assigned")
	digest := data["reviewEscalationDigest"].(map[string]any)
	is.Equal(digest["totalEscalated"], float64(1))
	groups := digest["groups"].([]any)
	is.Equal(len(groups), 1)
	group := groups[0].(map[string]any)
	is.Equal(group["owner"], "alice")
	is.Equal(group["type"], "low_confidence")
	is.Equal(group["escalationLevel"], "review_overdue")
	is.Equal(group["count"], float64(1))
	foundAnomaly := false
	for _, raw := range queue {
		candidate := raw.(map[string]any)
		if candidate["type"] == "source_trust_anomaly" {
			foundAnomaly = true
			is.Equal(candidate["sourceId"], "docs")
			is.Equal(candidate["action"], "credibility_drop")
		}
	}
	is.True(foundAnomaly)
	sourceAnomalies := data["sourceAnomalies"].([]any)
	is.Equal(len(sourceAnomalies), 1)
	sourceAnomaly := sourceAnomalies[0].(map[string]any)
	is.Equal(sourceAnomaly["type"], "source_trust_anomaly")
	is.Equal(sourceAnomaly["sourceId"], "docs")
	reviewDecisions := data["reviewDecisions"].([]any)
	is.Equal(len(reviewDecisions), 1)
	reviewDecision := reviewDecisions[0].(map[string]any)
	is.Equal(reviewDecision["reviewId"], reviewID)
	is.Equal(reviewDecision["decision"], "needs_evidence")
}

func TestGraphQLServer_Introspection(t *testing.T) {
	is := is.New(t)

	db := client.MustOpen(client.Options{})
	defer db.Close()

	srv := server.NewRESTServer(db)
	handler := srv.Handler()

	queryBody, _ := json.Marshal(map[string]any{
		"query": `{
			version {
				version
				apiVersion
				latestMigration
				features { name since status }
				migrations { version name }
			}
			features { name }
			migrations { version }
		}`,
	})
	req := httptest.NewRequest("POST", "/graphql", bytes.NewReader(queryBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	is.Equal(w.Code, http.StatusOK)
	var resp map[string]any
	is.NoErr(json.Unmarshal(w.Body.Bytes(), &resp))
	if errs, ok := resp["errors"].([]any); ok && len(errs) > 0 {
		t.Fatalf("graphql introspection errors: %v", errs)
	}
	data := resp["data"].(map[string]any)
	version := data["version"].(map[string]any)
	is.Equal(version["version"], buildinfo.Version)
	is.Equal(version["apiVersion"], "v1")
	wantMigrations := len(postgres.AvailableMigrations())
	is.Equal(version["latestMigration"], float64(wantMigrations))
	is.True(len(version["features"].([]any)) > 0)
	is.Equal(len(version["migrations"].([]any)), wantMigrations)
	is.True(len(data["features"].([]any)) > 0)
	is.Equal(len(data["migrations"].([]any)), wantMigrations)
}

func TestRESTServer_Stats(t *testing.T) {
	is := is.New(t)

	db := client.MustOpen(client.Options{})
	defer db.Close()

	srv := server.NewRESTServer(db)
	handler := srv.Handler()

	req := httptest.NewRequest("GET", "/v1/stats", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	is.Equal(w.Code, http.StatusOK)
}

func TestTenantMiddleware(t *testing.T) {
	is := is.New(t)

	var gotTenant string
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTenant = server.TenantFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	handler := server.TenantMiddleware(inner)

	// Via X-Tenant-ID header
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Tenant-ID", "acme-corp")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	is.Equal(gotTenant, "acme-corp")

	// Via Bearer token
	req2 := httptest.NewRequest("GET", "/", nil)
	req2.Header.Set("Authorization", "Bearer tenant123:secrettoken")
	w2 := httptest.NewRecorder()
	handler.ServeHTTP(w2, req2)

	is.Equal(gotTenant, "tenant123")
}
