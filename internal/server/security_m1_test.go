package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/antiartificial/contextdb/internal/admin"
	"github.com/antiartificial/contextdb/internal/observe"
	"github.com/antiartificial/contextdb/internal/server"
	"github.com/antiartificial/contextdb/pkg/client"
	"google.golang.org/grpc"
)

func TestM1_RBACPermissionsAndTenantIsolation(t *testing.T) {
	db := client.MustOpen(client.Options{})
	defer db.Close()

	reg, err := server.NewTokenRegistry(`["acme:read:r","acme:write:w","acme:admin:a","beta:admin:b"]`)
	if err != nil {
		t.Fatal(err)
	}
	restHandler := reg.Middleware(server.TenantMiddleware(server.NewRESTServer(db).Handler()))
	obsMux := http.NewServeMux()
	obsMux.Handle("/", observe.HandlerWithDB(db.Registry(), db))
	obsMux.Handle("/admin/", admin.NewWithTenant(db, server.TenantFromContext))
	obsHandler := reg.Middleware(server.TenantMiddleware(obsMux))

	// Seed a fact in acme/app using acme write token.
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/namespaces/app/write", strings.NewReader(`{"content":"acme secret deploy key","source_id":"ops"}`))
	req.Header.Set("Authorization", "Bearer acme:write:w")
	restHandler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("acme write = %d: %s", w.Code, w.Body.String())
	}

	// Read-only token must be allowed on POST /retrieve and read-only retry GET routes,
	// and MUST be rejected on POST /v1/namespaces/consensus/write (namespace name collision).
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/namespaces/app/retrieve", strings.NewReader(`{"text":"secret deploy","top_k":5}`))
	req.Header.Set("Authorization", "Bearer acme:read:r")
	restHandler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("read token POST /retrieve = %d: %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/namespaces/consensus/write", strings.NewReader(`{"content":"forged","source_id":"attacker"}`))
	req.Header.Set("Authorization", "Bearer acme:read:r")
	restHandler.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("read token POST /v1/namespaces/consensus/write = %d, want 403", w.Code)
	}

	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/v1/namespaces/app/review/handoff-webhooks/retry-candidates", nil)
	req.Header.Set("Authorization", "Bearer acme:read:r")
	restHandler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("read token GET retry-candidates = %d, want 200: %s", w.Code, w.Body.String())
	}

	// Read-only token must be forbidden on /debug/pprof/heap and /metrics.
	for _, p := range []string{"/debug/pprof/heap", "/metrics"} {
		w = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, p, nil)
		req.Header.Set("Authorization", "Bearer acme:read:r")
		obsHandler.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("read token GET %s = %d, want 403", p, w.Code)
		}
	}

	// /healthz and /readyz remain accessible without auth.
	for _, p := range []string{"/healthz", "/readyz"} {
		w = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, p, nil)
		obsHandler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("public GET %s = %d, want 200", p, w.Code)
		}
	}

	// Write token must be forbidden on admin operational routes.
	for _, p := range []string{
		"/v1/namespaces/app/acquisition/execute",
		"/v1/namespaces/app/review/handoff-webhooks/deliver",
		"/v1/namespaces/app/review/worker/cycle",
		"/v1/namespaces/app/recovery/reconcile",
	} {
		w = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodPost, p, strings.NewReader(`{}`))
		req.Header.Set("Authorization", "Bearer acme:write:w")
		restHandler.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("write token POST %s = %d, want 403", p, w.Code)
		}
	}

	// GraphQL tenant isolation: beta admin querying "acme/app" or "app" must not see acme data.
	gqlBody := `{"query":"{ search(namespace:\"acme/app\", query:\"secret\") { totalCount nodes { content } } }"}`
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/graphql", strings.NewReader(gqlBody))
	req.Header.Set("Authorization", "Bearer beta:admin:b")
	restHandler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("graphql beta = %d: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "acme secret deploy key") {
		t.Fatalf("cross-tenant GraphQL leak: %s", w.Body.String())
	}

	// GraphQL rejects GET mutations and excessive depth.
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, `/graphql?query=mutation+%7B+markUseful(namespace:%22app%22,nodeId:%2200000000-0000-0000-0000-000000000000%22)+%7B+action+%7D+%7D`, nil)
	req.Header.Set("Authorization", "Bearer acme:admin:a")
	restHandler.ServeHTTP(w, req)
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET mutation = %d, want 405", w.Code)
	}

	// Admin API tenant isolation: beta admin searching "acme/app" must not see acme nodes.
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/admin/api/search?ns=acme/app&q=secret", nil)
	req.Header.Set("Authorization", "Bearer beta:admin:b")
	obsHandler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("admin search = %d: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "acme secret deploy key") {
		t.Fatalf("cross-tenant Admin API leak: %s", w.Body.String())
	}

	// SSRF protection: acquisition execute to loopback must fail closed by default.
	t.Setenv("CONTEXTDB_ALLOW_PRIVATE_OUTBOUND", "")
	internalTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"items":[{"content":"internal-secret","source_id":"s"}]}`))
	}))
	defer internalTarget.Close()

	// Seed a low-confidence node so acquisition planner generates a task.
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/namespaces/ssrf/write", strings.NewReader(`{"content":"weak claim","source_id":"s","confidence":0.2}`))
	req.Header.Set("Authorization", "Bearer acme:admin:a")
	restHandler.ServeHTTP(w, req)

	execPayload, _ := json.Marshal(map[string]any{
		"execute": true,
		"budget":  1,
		"connectors": []map[string]any{{
			"id":                 "ssrf",
			"type":               "search",
			"endpoint":           internalTarget.URL,
			"allowed_source_ids": []string{"s"},
		}},
	})
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/namespaces/ssrf/acquisition/execute", bytes.NewReader(execPayload))
	req.Header.Set("Authorization", "Bearer acme:admin:a")
	restHandler.ServeHTTP(w, req)
	if strings.Contains(w.Body.String(), "internal-secret") {
		t.Fatalf("SSRF leaked internal target payload: %s", w.Body.String())
	}
}

func TestM1_ModeRemoteWithAuthToken(t *testing.T) {
	backend := client.MustOpen(client.Options{})
	defer backend.Close()
	reg, err := server.NewTokenRegistry(`["acme:admin:root"]`)
	if err != nil {
		t.Fatal(err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gs := grpc.NewServer(
		server.FormatGRPCCodec(),
		grpc.ChainUnaryInterceptor(reg.GRPCInterceptor(), server.TenantInterceptor()),
		grpc.ChainStreamInterceptor(reg.GRPCStreamInterceptor(), server.TenantStreamInterceptor()),
	)
	server.NewGRPCService(backend).Register(gs)
	go gs.Serve(lis)
	defer gs.Stop()

	remoteDB, err := client.Open(client.Options{
		Mode:      client.ModeRemote,
		Addr:      lis.Addr().String(),
		AuthToken: "acme:admin:root",
	})
	if err != nil {
		t.Fatalf("open authenticated ModeRemote: %v", err)
	}
	defer remoteDB.Close()

	ns := remoteDB.Namespace("app", "")
	res, err := ns.Write(context.Background(), client.WriteRequest{
		Content:  "remote authenticated fact",
		SourceID: "ops",
	})
	if err != nil || !res.Admitted {
		t.Fatalf("remote authenticated write failed: %+v, err=%v", res, err)
	}
}
