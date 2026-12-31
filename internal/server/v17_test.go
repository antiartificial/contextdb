package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/antiartificial/contextdb/pkg/client"
)

func TestV17BranchQuorumAndVirtualViewsREST(t *testing.T) {
	db, err := client.Open(client.Options{VectorDimensions: 4})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	reg, err := NewTokenRegistry(`["tenantA:read,write,admin:tokA","tenantB:read,write:tokB","tenantA:read:tokARead"]`)
	if err != nil {
		t.Fatalf("token registry: %v", err)
	}
	rest := NewRESTServer(db)
	handler := reg.Middleware(rest.Handler())

	doReq := func(method, path, token string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// Stage branch claim and test quorum via REST.
	rec := doReq(http.MethodPost, "/v1/namespaces/prod/branches/rel-1/write", "tenantA:read,write,admin:tokA", map[string]any{
		"content":    "Zero-downtime migration verified",
		"source_id":  "agent-1",
		"confidence": 0.9,
		"vector":     []float32{1, 0, 0, 0},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("branch write status %d: %s", rec.Code, rec.Body.String())
	}

	// First endorsement.
	rec = doReq(http.MethodPost, "/v1/namespaces/prod/branches/rel-1/endorse", "tenantA:read,write,admin:tokA", map[string]any{
		"agent_id": "agent-1",
		"note":     "lgtm",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("endorse 1 status %d: %s", rec.Code, rec.Body.String())
	}

	// Promote requiring quorum=2 must return 409 Conflict and queue for review.
	rec = doReq(http.MethodPost, "/v1/namespaces/prod/branches/rel-1/promote", "tenantA:read,write,admin:tokA", map[string]any{
		"required_quorum":          2,
		"queue_blocked_for_review": true,
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 when quorum unmet, got %d: %s", rec.Code, rec.Body.String())
	}

	// Second endorsement allows promotion.
	rec = doReq(http.MethodPost, "/v1/namespaces/prod/branches/rel-1/endorse", "tenantA:read,write,admin:tokA", map[string]any{
		"agent_id": "agent-2",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("endorse 2 status %d: %s", rec.Code, rec.Body.String())
	}

	rec = doReq(http.MethodPost, "/v1/namespaces/prod/branches/rel-1/promote", "tenantA:read,write,admin:tokA", map[string]any{
		"required_quorum": 2,
		"actor":           "agent-2",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 when quorum met, got %d: %s", rec.Code, rec.Body.String())
	}

	// Write tenantB secret claim to verify virtual view tenant isolation.
	rec = doReq(http.MethodPost, "/v1/namespaces/secret/write", "tenantB:read,write:tokB", map[string]any{
		"content":    "Tenant B private billing key",
		"source_id":  "b-src",
		"confidence": 0.95,
		"vector":     []float32{1, 0, 0, 0},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("tenantB write status %d: %s", rec.Code, rec.Body.String())
	}

	// Write second namespace for tenantA.
	rec = doReq(http.MethodPost, "/v1/namespaces/shared/write", "tenantA:read,write,admin:tokA", map[string]any{
		"content":    "Shared org policy for migrations",
		"source_id":  "org-src",
		"confidence": 0.9,
		"vector":     []float32{1, 0, 0, 0},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("tenantA shared write status %d: %s", rec.Code, rec.Body.String())
	}

	// Read-only token can query virtual view spanning tenantA's namespaces.
	rec = doReq(http.MethodPost, "/v1/views/retrieve", "tenantA:read:tokARead", map[string]any{
		"layers": []map[string]any{
			{"namespace": "prod", "weight": 1.4},
			{"namespace": "shared", "weight": 1.0},
		},
		"text":   "migration",
		"vector": []float32{1, 0, 0, 0},
		"top_k":  5,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("view retrieve status %d: %s", rec.Code, rec.Body.String())
	}
	var viewResp struct {
		Results []struct {
			LayerNamespace string  `json:"layer_namespace"`
			LayerWeight    float64 `json:"layer_weight"`
		} `json:"results"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &viewResp); err != nil {
		t.Fatalf("decode view resp: %v", err)
	}
	if len(viewResp.Results) != 2 || viewResp.Results[0].LayerNamespace != "tenantA/prod" {
		t.Fatalf("expected 2 results led by tenantA/prod, got %+v", viewResp.Results)
	}

	// Cross-tenant namespace prefix attempt must be rejected with 403.
	rec = doReq(http.MethodPost, "/v1/views/retrieve", "tenantA:read:tokARead", map[string]any{
		"layers": []map[string]any{
			{"namespace": "tenantB/secret", "weight": 1.0},
		},
		"text":  "billing",
		"top_k": 5,
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-tenant view layer, got %d: %s", rec.Code, rec.Body.String())
	}
}
