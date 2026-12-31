package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/antiartificial/contextdb/internal/admin"
	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/internal/server"
	"github.com/antiartificial/contextdb/pkg/client"
)

func TestAdminV3LiveEventsSSEAndAPIKeys(t *testing.T) {
	ctx := context.Background()
	db, err := client.Open(client.Options{VectorDimensions: 4})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	ns := db.Namespace("acme/ops", namespace.ModeBeliefSystem)
	if _, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Service mesh mTLS enabled",
		SourceID:   "sec-bot",
		Confidence: 0.9,
		Vector:     []float32{1, 0, 0, 0},
	}); err != nil {
		t.Fatalf("write: %v", err)
	}

	handler := admin.NewWithTenant(db, func(context.Context) string { return "acme" })

	// 1. SSE live event stream returns replayed namespace events in text/event-stream format.
	sseReq := httptest.NewRequest(http.MethodGet, "/admin/api/events/stream?ns=ops&once=1", nil)
	sseRec := httptest.NewRecorder()
	handler.ServeHTTP(sseRec, sseReq)
	if sseRec.Code != http.StatusOK {
		t.Fatalf("sse status %d: %s", sseRec.Code, sseRec.Body.String())
	}
	if ct := sseRec.Header().Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", ct)
	}
	if !strings.Contains(sseRec.Body.String(), "data: ") || !strings.Contains(sseRec.Body.String(), "acme/ops") {
		t.Fatalf("expected replayed SSE event for acme/ops, got: %s", sseRec.Body.String())
	}

	// 2. Create API key via Admin UI v3 endpoint and confirm it authenticates via server.APIKeyStore!
	createBody, _ := json.Marshal(map[string]any{
		"name":        "ops-reader",
		"tenant":      "acme",
		"permissions": []string{"read", "write"},
		"ttl_seconds": 3600,
	})
	createReq := httptest.NewRequest(http.MethodPost, "/admin/api/keys", bytes.NewReader(createBody))
	createRec := httptest.NewRecorder()
	handler.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create key status %d: %s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		Key    string `json:"key"`
		Record struct {
			ID     string `json:"id"`
			Tenant string `json:"tenant"`
		} `json:"record"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create key: %v", err)
	}
	if !strings.HasPrefix(created.Key, "cdb_") || created.Record.ID == "" {
		t.Fatalf("unexpected created key payload: %+v", created)
	}

	// Cross-verify authentication using server.APIKeyStore over the shared KVStore.
	_, _, kv, _ := db.Stores()
	keyStore := server.NewAPIKeyStore(kv)
	tok, ok := keyStore.Authenticate(ctx, created.Key)
	if !ok || tok.Tenant != "acme" || !tok.HasPermission(server.PermWrite) {
		t.Fatalf("key created in Admin UI must authenticate in server.APIKeyStore: ok=%v tok=%+v", ok, tok)
	}

	// 3. List API keys returns the redacted record.
	listReq := httptest.NewRequest(http.MethodGet, "/admin/api/keys", nil)
	listRec := httptest.NewRecorder()
	handler.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK || !strings.Contains(listRec.Body.String(), created.Record.ID) {
		t.Fatalf("list keys failed %d: %s", listRec.Code, listRec.Body.String())
	}

	// 4. Revoke API key invalidates authentication immediately.
	revReq := httptest.NewRequest(http.MethodPost, "/admin/api/keys/"+created.Record.ID+"/revoke", nil)
	revRec := httptest.NewRecorder()
	handler.ServeHTTP(revRec, revReq)
	if revRec.Code != http.StatusOK {
		t.Fatalf("revoke key status %d: %s", revRec.Code, revRec.Body.String())
	}
	if _, ok := keyStore.Authenticate(ctx, created.Key); ok {
		t.Fatalf("revoked key must no longer authenticate")
	}
}
