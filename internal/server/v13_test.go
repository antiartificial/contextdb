package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store"
	"github.com/antiartificial/contextdb/pkg/client"
)

func doJSONRequest(t *testing.T, ts *httptest.Server, method, path, token string, body any) (*http.Response, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req, err := http.NewRequest(method, ts.URL+path, &buf)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, path, err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("do %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp, out
}

func TestRESTv13BranchesProvenanceAuditAndCalibration(t *testing.T) {
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	auth, err := NewTokenRegistry(`["acme:read:r-secret","acme:write:w-secret"]`)
	if err != nil {
		t.Fatalf("NewTokenRegistry: %v", err)
	}
	restSrv := NewRESTServer(db)
	ts := httptest.NewServer(auth.Middleware(TenantMiddleware(restSrv.Handler())))
	defer ts.Close()

	const (
		readTok  = "acme:read:r-secret"
		writeTok = "acme:write:w-secret"
	)

	// Label trusted source in base namespace so high-confidence interference guard activates.
	resp, _ := doJSONRequest(t, ts, http.MethodPost, "/v1/namespaces/ops/sources/label", writeTok, map[string]any{
		"external_id": "sre-lead",
		"labels":      []string{"moderator"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("label source status = %d, want 200", resp.StatusCode)
	}

	// Base write with provenance.
	capturedAt := time.Now().UTC().Truncate(time.Second)
	resp, baseWrite := doJSONRequest(t, ts, http.MethodPost, "/v1/namespaces/ops/write", writeTok, map[string]any{
		"content":    "Payment gateway uses TLS 1.3",
		"source_id":  "sre-lead",
		"labels":     []string{"Claim"},
		"vector":     []float32{1, 0, 0, 0},
		"confidence": 0.95,
		"provenance": core.Provenance{
			AgentID:      "agent-sec",
			SessionID:    "sess-42",
			ToolCallID:   "call-1",
			PromptSHA256: "abc123",
			SourceURL:    "https://runbooks.internal/tls",
			CapturedAt:   &capturedAt,
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("base write status = %d, want 200", resp.StatusCode)
	}
	baseNodeID, _ := baseWrite["node_id"].(string)
	if baseNodeID == "" {
		t.Fatalf("expected base node_id, got %+v", baseWrite)
	}

	// Narrative returns structured provenance metadata on the cited claim.
	resp, narrative := doJSONRequest(t, ts, http.MethodGet, "/v1/namespaces/ops/nodes/"+baseNodeID+"/narrative", readTok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("narrative status = %d, want 200", resp.StatusCode)
	}
	claimObj, _ := narrative["claim"].(map[string]any)
	prov, _ := claimObj["provenance"].(map[string]any)
	if prov["agent_id"] != "agent-sec" || prov["tool_call_id"] != "call-1" || prov["source_url"] != "https://runbooks.internal/tls" {
		t.Fatalf("unexpected narrative provenance: %+v (claim=%+v)", prov, claimObj)
	}

	// RBAC: read token cannot write to a branch, promote, discard, or fit calibration.
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/v1/namespaces/ops/branches/exp1/write", map[string]any{"content": "x"}},
		{http.MethodPost, "/v1/namespaces/ops/branches/exp1/promote", map[string]any{}},
		{http.MethodDelete, "/v1/namespaces/ops/branches/exp1", nil},
		{http.MethodPost, "/v1/namespaces/ops/calibration/fit", map[string]any{}},
	} {
		r, _ := doJSONRequest(t, ts, tc.method, tc.path, readTok, tc.body)
		if r.StatusCode != http.StatusForbidden {
			t.Fatalf("read token %s %s status = %d, want 403", tc.method, tc.path, r.StatusCode)
		}
	}

	// Stage a conflicting claim on branch exp1.
	resp, branchWrite := doJSONRequest(t, ts, http.MethodPost, "/v1/namespaces/ops/branches/exp1/write", writeTok, map[string]any{
		"content":    "Payment gateway does not use TLS 1.3",
		"source_id":  "agent-draft",
		"labels":     []string{"Claim"},
		"vector":     []float32{0.99, 0.14, 0, 0},
		"confidence": 0.45,
		"provenance": core.Provenance{AgentID: "agent-draft", ToolCallID: "call-2"},
	})
	if resp.StatusCode != http.StatusOK || branchWrite["admitted"] != true {
		t.Fatalf("branch write status=%d body=%+v", resp.StatusCode, branchWrite)
	}

	// Read token can retrieve from branch overlay and inspect diff.
	resp, retOut := doJSONRequest(t, ts, http.MethodPost, "/v1/namespaces/ops/branches/exp1/retrieve", readTok, map[string]any{
		"vector": []float32{1, 0, 0, 0},
		"top_k":  5,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("branch retrieve status = %d, want 200", resp.StatusCode)
	}
	if results, _ := retOut["results"].([]any); len(results) < 2 {
		t.Fatalf("branch retrieve results = %d, want >= 2 (body=%+v)", len(results), retOut)
	}

	resp, diffOut := doJSONRequest(t, ts, http.MethodGet, "/v1/namespaces/ops/branches/exp1/diff", readTok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("branch diff status = %d, want 200", resp.StatusCode)
	}
	if conflicts, _ := diffOut["conflicts"].([]any); len(conflicts) == 0 {
		t.Fatalf("expected branch diff conflicts, got %+v", diffOut)
	}

	// Promote without override must fail with 409 Conflict.
	resp, promBlocked := doJSONRequest(t, ts, http.MethodPost, "/v1/namespaces/ops/branches/exp1/promote", writeTok, map[string]any{})
	if resp.StatusCode != http.StatusConflict || promBlocked["promoted"] != false {
		t.Fatalf("blocked promote status=%d body=%+v", resp.StatusCode, promBlocked)
	}

	// Promote with explicit overrides succeeds with 200.
	resp, promOK := doJSONRequest(t, ts, http.MethodPost, "/v1/namespaces/ops/branches/exp1/promote", writeTok, map[string]any{
		"allow_conflicts":    true,
		"allow_interference": true,
		"actor":              "reviewer-1",
	})
	if resp.StatusCode != http.StatusOK || promOK["promoted"] != true {
		t.Fatalf("override promote status=%d body=%+v", resp.StatusCode, promOK)
	}

	// Discard another scratch branch.
	resp, _ = doJSONRequest(t, ts, http.MethodPost, "/v1/namespaces/ops/branches/scratch/write", writeTok, map[string]any{
		"content": "temporary scratch note",
		"vector":  []float32{0, 1, 0, 0},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("scratch write status = %d", resp.StatusCode)
	}
	resp, discOut := doJSONRequest(t, ts, http.MethodDelete, "/v1/namespaces/ops/branches/scratch?reason=cleanup", writeTok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("discard status = %d, want 200", resp.StatusCode)
	}
	if discOut["discarded"].(float64) < 1 {
		t.Fatalf("expected discarded >= 1, got %+v", discOut)
	}

	// Audit chain verification: valid before tampering (200), detects tampering (409).
	resp, verifyOK := doJSONRequest(t, ts, http.MethodGet, "/v1/namespaces/ops/audit/verify", readTok, nil)
	if resp.StatusCode != http.StatusOK || verifyOK["valid"] != true {
		t.Fatalf("audit verify status=%d body=%+v", resp.StatusCode, verifyOK)
	}

	// Inject a broken chained event directly into the tenant-scoped namespace log to verify 409 detection.
	_, _, _, evlog := db.Stores()
	if err := evlog.Append(context.Background(), store.Event{
		ID:        uuid.New(),
		Namespace: "acme/ops",
		Type:      store.EventType("branch_promoted"),
		Payload:   []byte(`{"prev_event_hash":"deadbeef","event_hash":"badbadbad","tampered":true}`),
		TxTime:    time.Now().UTC(),
	}); err != nil {
		t.Fatalf("append tampered event: %v", err)
	}
	resp, verifyBad := doJSONRequest(t, ts, http.MethodGet, "/v1/namespaces/ops/audit/verify", readTok, nil)
	if resp.StatusCode != http.StatusConflict || verifyBad["valid"] != false {
		t.Fatalf("tampered audit verify status=%d body=%+v", resp.StatusCode, verifyBad)
	}

	// Calibration endpoints: initially unfitted, then fit over feedback outcomes, then persisted GET.
	resp, calBefore := doJSONRequest(t, ts, http.MethodGet, "/v1/namespaces/ops/calibration", readTok, nil)
	if resp.StatusCode != http.StatusOK || calBefore["fitted"] != false {
		t.Fatalf("initial calibration status=%d body=%+v", resp.StatusCode, calBefore)
	}

	// Append overconfident validation/refutation feedback events in acme/ops.
	for i := 0; i < 12; i++ {
		action := "refute"
		if i%3 == 0 {
			action = "validate"
		}
		_ = evlog.Append(context.Background(), store.Event{
			ID:        uuid.New(),
			Namespace: "acme/ops",
			Type:      store.EventType("feedback"),
			Payload:   []byte(`{"action":"` + action + `","prior_confidence":0.9}`),
			TxTime:    time.Now().UTC(),
		})
	}
	resp, calFit := doJSONRequest(t, ts, http.MethodPost, "/v1/namespaces/ops/calibration/fit", writeTok, map[string]any{})
	if resp.StatusCode != http.StatusOK || calFit["fitted"] != true {
		t.Fatalf("fit calibration status=%d body=%+v", resp.StatusCode, calFit)
	}
	if calFit["post_brier_score"].(float64) >= calFit["pre_brier_score"].(float64) {
		t.Fatalf("expected post_brier_score < pre_brier_score, got %+v", calFit)
	}
	resp, calAfter := doJSONRequest(t, ts, http.MethodGet, "/v1/namespaces/ops/calibration", readTok, nil)
	if resp.StatusCode != http.StatusOK || calAfter["fitted"] != true {
		t.Fatalf("get calibration after fit status=%d body=%+v", resp.StatusCode, calAfter)
	}
}
