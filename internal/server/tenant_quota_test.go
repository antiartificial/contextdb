package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/antiartificial/contextdb/pkg/client"
)

func TestTenantQuotaStorageCapsAndQPS(t *testing.T) {
	db, err := client.Open(client.Options{VectorDimensions: 4})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	reg, err := NewTokenRegistry(`["acme:read,write,admin:tokAcme","beta:read,write,admin:tokBeta"]`)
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
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// 1. Configure max_nodes = 1 for tenant acme.
	rec := doReq(http.MethodPut, "/v1/admin/tenants/acme/quota", "acme:read,write,admin:tokAcme", map[string]any{
		"max_nodes": 1,
		"max_bytes": 10000,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("put quota status %d: %s", rec.Code, rec.Body.String())
	}

	// Cross-tenant quota access must be forbidden.
	rec = doReq(http.MethodGet, "/v1/admin/tenants/acme/quota", "beta:read,write,admin:tokBeta", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-tenant quota read, got %d", rec.Code)
	}

	// 2. First write succeeds; second write hits max_nodes=1 -> 403 Forbidden.
	rec = doReq(http.MethodPost, "/v1/namespaces/prod/write", "acme:read,write,admin:tokAcme", map[string]any{
		"content": "Claim 1", "source_id": "s1", "skip_dedup": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("first write status %d: %s", rec.Code, rec.Body.String())
	}
	rec = doReq(http.MethodPost, "/v1/namespaces/prod/write", "acme:read,write,admin:tokAcme", map[string]any{
		"content": "Claim 2", "source_id": "s1", "skip_dedup": true,
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when max_nodes exceeded, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Usage endpoint reports 1 written node and 1 quota exceeded event.
	rec = doReq(http.MethodGet, "/v1/admin/tenants/acme/usage", "acme:read,write,admin:tokAcme", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("usage status %d: %s", rec.Code, rec.Body.String())
	}
	var usage TenantUsage
	if err := json.Unmarshal(rec.Body.Bytes(), &usage); err != nil {
		t.Fatalf("decode usage: %v", err)
	}
	if usage.NodesWritten != 1 || usage.QuotaExceededTotal != 1 {
		t.Fatalf("unexpected usage snapshot: %+v", usage)
	}

	// 4. QPS quota enforces 429 Too Many Requests with Retry-After header.
	rec = doReq(http.MethodPut, "/v1/admin/tenants/beta/quota", "beta:read,write,admin:tokBeta", map[string]any{
		"max_qps": 0.5,
		"burst":   1,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("put beta quota status %d: %s", rec.Code, rec.Body.String())
	}
	_ = doReq(http.MethodGet, "/v1/ping", "beta:read,write,admin:tokBeta", nil)
	rec = doReq(http.MethodGet, "/v1/ping", "beta:read,write,admin:tokBeta", nil)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After, got %d headers=%v", rec.Code, rec.Header())
	}
}
