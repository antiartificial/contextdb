package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/antiartificial/contextdb/pkg/client"
)

func TestRESTv15ComplianceGDPRJWKSKMSRotateAndGovernancePolicy(t *testing.T) {
	masterKey := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	db := client.MustOpen(client.Options{
		Mode:         client.ModeEmbedded,
		KMSMasterKey: masterKey,
	})
	defer db.Close()

	auth, err := NewTokenRegistry(`["acme:read:r-tok","acme:write:w-tok","acme:admin:a-tok"]`)
	if err != nil {
		t.Fatalf("NewTokenRegistry: %v", err)
	}
	restSrv := NewRESTServer(db)
	ts := httptest.NewServer(auth.Middleware(TenantMiddleware(restSrv.Handler())))
	defer ts.Close()

	const (
		readTok  = "acme:read:r-tok"
		writeTok = "acme:write:w-tok"
		adminTok = "acme:admin:a-tok"
	)

	// 1. Governance Policy RBAC + Enforcement (PUT requires admin, GET allows read).
	polPayload := map[string]any{
		"default_ttl_seconds": 3600,
		"redact_pii":          true,
		"allowed_sources":     []string{"trusted-ehr", "user:alice"},
		"required_tags":       []string{"approved"},
		"denied_tags":         []string{"restricted"},
	}
	if r, _ := doJSONRequest(t, ts, http.MethodPut, "/v1/namespaces/med/policy", writeTok, polPayload); r.StatusCode != http.StatusForbidden {
		t.Fatalf("write token PUT policy = %d, want 403", r.StatusCode)
	}
	r, saved := doJSONRequest(t, ts, http.MethodPut, "/v1/namespaces/med/policy", adminTok, polPayload)
	if r.StatusCode != http.StatusOK || saved["configured"] != true {
		t.Fatalf("admin PUT policy status=%d body=%+v", r.StatusCode, saved)
	}
	if r, got := doJSONRequest(t, ts, http.MethodGet, "/v1/namespaces/med/policy", readTok, nil); r.StatusCode != http.StatusOK || got["configured"] != true {
		t.Fatalf("read GET policy status=%d body=%+v", r.StatusCode, got)
	}

	// Disallowed source is rejected by governance policy.
	r, deniedW := doJSONRequest(t, ts, http.MethodPost, "/v1/namespaces/med/write", writeTok, map[string]any{
		"content":   "Unauthorized source note",
		"source_id": "rogue-scraper",
		"labels":    []string{"Claim", "approved"},
		"vector":    []float32{1, 0, 0, 0},
	})
	if r.StatusCode != http.StatusOK || deniedW["admitted"] != false {
		t.Fatalf("expected disallowed source rejected, status=%d body=%+v", r.StatusCode, deniedW)
	}

	// Allowed source with PII -> redacted before storage, plus ABAC approved vs restricted nodes.
	r, okW := doJSONRequest(t, ts, http.MethodPost, "/v1/namespaces/med/write", writeTok, map[string]any{
		"content":   "Patient alice@clinic.test SSN 123-45-6789 is stable",
		"source_id": "user:alice",
		"labels":    []string{"Claim", "approved"},
		"vector":    []float32{1, 0, 0, 0},
	})
	if r.StatusCode != http.StatusOK || okW["admitted"] != true {
		t.Fatalf("allowed write failed: status=%d body=%+v", r.StatusCode, okW)
	}
	r, resW := doJSONRequest(t, ts, http.MethodPost, "/v1/namespaces/med/write", writeTok, map[string]any{
		"content":   "Restricted internal diagnosis",
		"source_id": "trusted-ehr",
		"labels":    []string{"Claim", "approved", "restricted"},
		"vector":    []float32{0, 1, 0, 0},
	})
	if r.StatusCode != http.StatusOK || resW["admitted"] != true {
		t.Fatalf("restricted write failed: status=%d body=%+v", r.StatusCode, resW)
	}

	// Retrieve must return redacted text for approved node and exclude restricted node via ABAC.
	r, retOut := doJSONRequest(t, ts, http.MethodPost, "/v1/namespaces/med/retrieve", readTok, map[string]any{
		"vector": []float32{0.7, 0.7, 0, 0},
		"top_k":  10,
	})
	if r.StatusCode != http.StatusOK {
		t.Fatalf("retrieve status=%d", r.StatusCode)
	}
	results, _ := retOut["results"].([]any)
	if len(results) != 1 {
		t.Fatalf("expected exactly 1 ABAC-permitted result, got %d: %+v", len(results), results)
	}
	props := results[0].(map[string]any)["properties"].(map[string]any)
	txt, _ := props["text"].(string)
	if strings.Contains(txt, "alice@clinic.test") || strings.Contains(txt, "123-45-6789") || !strings.Contains(txt, "[REDACTED_EMAIL]") {
		t.Fatalf("expected PII redacted in stored text, got %q", txt)
	}

	// 2. Online Tenant DEK Rotation via POST /v1/admin/kms/rotate (admin only).
	if r, _ := doJSONRequest(t, ts, http.MethodPost, "/v1/admin/kms/rotate", writeTok, map[string]any{"namespaces": []string{"med"}}); r.StatusCode != http.StatusForbidden {
		t.Fatalf("write token rotate = %d, want 403", r.StatusCode)
	}
	r, rotOut := doJSONRequest(t, ts, http.MethodPost, "/v1/admin/kms/rotate", adminTok, map[string]any{"namespaces": []string{"med"}})
	if r.StatusCode != http.StatusOK || rotOut["new_version"].(float64) != 2 || rotOut["reencrypted_nodes"].(float64) < 2 {
		t.Fatalf("kms rotate status=%d body=%+v", r.StatusCode, rotOut)
	}

	// 3. Persistent GDPR signing key + GET /v1/gdpr/public-keys JWKS + certificate verification.
	r, jwks := doJSONRequest(t, ts, http.MethodGet, "/v1/gdpr/public-keys", readTok, nil)
	if r.StatusCode != http.StatusOK || len(jwks["keys"].([]any)) != 1 {
		t.Fatalf("gdpr public keys status=%d body=%+v", r.StatusCode, jwks)
	}
	expectedKid := jwks["keys"].([]any)[0].(map[string]any)["kid"].(string)

	r, eraseOut := doJSONRequest(t, ts, http.MethodPost, "/v1/namespaces/med/gdpr/erase", adminTok, map[string]any{
		"source_id": "user:alice",
		"reason":    "GDPR Article 17",
	})
	if r.StatusCode != http.StatusOK {
		t.Fatalf("gdpr erase status=%d body=%+v", r.StatusCode, eraseOut)
	}
	cert, _ := eraseOut["certificate"].(map[string]any)
	if cert["key_id"] != expectedKid {
		t.Fatalf("cert key_id=%v want persistent %q", cert["key_id"], expectedKid)
	}

	// Verify valid certificate returns 200; tampered certificate returns 409.
	r, verOK := doJSONRequest(t, ts, http.MethodPost, "/v1/gdpr/certificates/verify", readTok, cert)
	if r.StatusCode != http.StatusOK || verOK["valid"] != true {
		t.Fatalf("verify valid cert status=%d body=%+v", r.StatusCode, verOK)
	}
	cert["nodes_retracted"] = 999
	r, verBad := doJSONRequest(t, ts, http.MethodPost, "/v1/gdpr/certificates/verify", readTok, cert)
	if r.StatusCode != http.StatusConflict || verBad["valid"] != false {
		t.Fatalf("verify tampered cert status=%d body=%+v", r.StatusCode, verBad)
	}
}
