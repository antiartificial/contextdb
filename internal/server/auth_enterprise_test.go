package server

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/antiartificial/contextdb/pkg/client"
)

func signRS256JWT(t *testing.T, priv *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	hdr, _ := json.Marshal(map[string]any{"alg": "RS256", "typ": "JWT", "kid": kid})
	pld, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(pld)
	digest := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("sign RS256: %v", err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func signES256JWT(t *testing.T, priv *ecdsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	hdr, _ := json.Marshal(map[string]any{"alg": "ES256", "typ": "JWT", "kid": kid})
	pld, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(pld)
	digest := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, priv, digest[:])
	if err != nil {
		t.Fatalf("sign ES256: %v", err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func rsaToJWK(kid string, pub *rsa.PublicKey) jwkKey {
	return jwkKey{
		Kty: "RSA",
		Kid: kid,
		Alg: "RS256",
		Use: "sig",
		N:   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		E:   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
	}
}

func ecToJWK(kid string, pub *ecdsa.PublicKey) jwkKey {
	xBytes := make([]byte, 32)
	yBytes := make([]byte, 32)
	pub.X.FillBytes(xBytes)
	pub.Y.FillBytes(yBytes)
	return jwkKey{
		Kty: "EC",
		Kid: kid,
		Alg: "ES256",
		Use: "sig",
		Crv: "P-256",
		X:   base64.RawURLEncoding.EncodeToString(xBytes),
		Y:   base64.RawURLEncoding.EncodeToString(yBytes),
	}
}

func TestOIDCAndDynamicAPIKeysAcrossRESTGraphQLGRPCAndAdmin(t *testing.T) {
	rsaPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	ecPriv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate EC key: %v", err)
	}

	var jwksMu sync.RWMutex
	jwksKeys := []jwkKey{rsaToJWK("rsa-1", &rsaPriv.PublicKey)}
	jwksSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		jwksMu.RLock()
		doc := jwkDocument{Keys: append([]jwkKey(nil), jwksKeys...)}
		jwksMu.RUnlock()
		writeJSON(w, http.StatusOK, doc)
	}))
	defer jwksSrv.Close()

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()
	_, _, kv, _ := db.Stores()

	verifier, err := NewOIDCVerifier(OIDCConfig{
		Issuer:   "https://idp.example.com",
		Audience: "contextdb-api",
		JWKSURL:  jwksSrv.URL,
	})
	if err != nil {
		t.Fatalf("NewOIDCVerifier: %v", err)
	}
	keyStore := NewAPIKeyStore(kv)
	auth, err := NewTokenRegistry(`["acme:admin:static-admin"]`)
	if err != nil {
		t.Fatalf("NewTokenRegistry: %v", err)
	}
	auth = auth.WithOIDC(verifier).WithAPIKeyStore(keyStore)

	restSrv := NewRESTServer(db)
	ts := httptest.NewServer(auth.Middleware(TenantMiddleware(restSrv.Handler())))
	defer ts.Close()

	// Start gRPC server with the same TokenRegistry.
	grpcSrv := grpc.NewServer(
		grpc.ChainUnaryInterceptor(auth.GRPCInterceptor(), TenantInterceptor()),
		FormatGRPCCodec(),
	)
	NewGRPCService(db).Register(grpcSrv)
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer lis.Close()
	go func() { _ = grpcSrv.Serve(lis) }()
	defer grpcSrv.Stop()

	conn, err := grpc.NewClient(lis.Addr().String(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.ForceCodec(GRPCCodec{})),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	now := time.Now().UTC()

	// 1. Valid RS256 admin JWT succeeds across REST, GraphQL, gRPC, and Admin API.
	adminJWT := signRS256JWT(t, rsaPriv, "rsa-1", map[string]any{
		"iss":         "https://idp.example.com",
		"aud":         []string{"contextdb-api"},
		"exp":         now.Add(10 * time.Minute).Unix(),
		"tenant":      "acme",
		"permissions": []string{"admin"},
	})

	resp, _ := doJSONRequest(t, ts, http.MethodGet, "/v1/ping", adminJWT, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("RS256 REST /v1/ping = %d, want 200", resp.StatusCode)
	}
	resp, _ = doJSONRequest(t, ts, http.MethodPost, "/graphql", adminJWT, map[string]any{"query": "{ __typename }"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("RS256 GraphQL = %d, want 200", resp.StatusCode)
	}
	var pingOut map[string]any
	gctx := metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+adminJWT)
	if err := conn.Invoke(gctx, "/contextdb.v1.ContextDB/Ping", map[string]any{}, &pingOut); err != nil {
		t.Fatalf("RS256 gRPC Ping failed: %v", err)
	}

	// 2. Key rotation: add ES256 key to JWKS; verifier refreshes on unknown kid and accepts ES256 JWT.
	jwksMu.Lock()
	jwksKeys = append(jwksKeys, ecToJWK("ec-2", &ecPriv.PublicKey))
	jwksMu.Unlock()
	es256JWT := signES256JWT(t, ecPriv, "ec-2", map[string]any{
		"iss":         "https://idp.example.com",
		"aud":         "contextdb-api",
		"exp":         now.Add(10 * time.Minute).Unix(),
		"tenant":      "acme",
		"permissions": "read,write",
	})
	resp, _ = doJSONRequest(t, ts, http.MethodPost, "/v1/namespaces/app/write", es256JWT, map[string]any{
		"content": "ES256 rotated key write",
		"vector":  []float32{1, 0, 0, 0},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("ES256 rotated write = %d, want 200", resp.StatusCode)
	}
	// Non-admin ES256 token must be rejected from Admin API.
	resp, _ = doJSONRequest(t, ts, http.MethodGet, "/v1/admin/keys", es256JWT, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin /v1/admin/keys = %d, want 403", resp.StatusCode)
	}

	// 3. Reject expired JWT, wrong issuer, wrong audience, and cross-tenant header across REST, GraphQL, gRPC.
	expiredJWT := signRS256JWT(t, rsaPriv, "rsa-1", map[string]any{
		"iss": "https://idp.example.com", "aud": "contextdb-api", "exp": now.Add(-time.Minute).Unix(), "tenant": "acme", "permissions": []string{"read"},
	})
	wrongIssJWT := signRS256JWT(t, rsaPriv, "rsa-1", map[string]any{
		"iss": "https://evil.example.com", "aud": "contextdb-api", "exp": now.Add(time.Minute).Unix(), "tenant": "acme", "permissions": []string{"read"},
	})
	wrongAudJWT := signRS256JWT(t, rsaPriv, "rsa-1", map[string]any{
		"iss": "https://idp.example.com", "aud": "other-service", "exp": now.Add(time.Minute).Unix(), "tenant": "acme", "permissions": []string{"read"},
	})
	for name, badTok := range map[string]string{
		"expired":   expiredJWT,
		"wrong_iss": wrongIssJWT,
		"wrong_aud": wrongAudJWT,
	} {
		if r, _ := doJSONRequest(t, ts, http.MethodGet, "/v1/ping", badTok, nil); r.StatusCode != http.StatusForbidden {
			t.Fatalf("%s REST = %d, want 403", name, r.StatusCode)
		}
		if r, _ := doJSONRequest(t, ts, http.MethodPost, "/graphql", badTok, map[string]any{"query": "{ __typename }"}); r.StatusCode != http.StatusForbidden {
			t.Fatalf("%s GraphQL = %d, want 403", name, r.StatusCode)
		}
		badCtx := metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+badTok)
		if err := conn.Invoke(badCtx, "/contextdb.v1.ContextDB/Ping", map[string]any{}, &pingOut); status.Code(err) != codes.PermissionDenied {
			t.Fatalf("%s gRPC err = %v, want PermissionDenied", name, err)
		}
	}

	// Cross-tenant header rejection on REST and gRPC.
	reqCross, _ := http.NewRequest(http.MethodGet, ts.URL+"/v1/ping", nil)
	reqCross.Header.Set("Authorization", "Bearer "+adminJWT)
	reqCross.Header.Set("X-Tenant-ID", "other-tenant")
	respCross, err := ts.Client().Do(reqCross)
	if err != nil {
		t.Fatal(err)
	}
	respCross.Body.Close()
	if respCross.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-tenant REST = %d, want 403", respCross.StatusCode)
	}
	crossCtx := metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+adminJWT, "x-tenant-id", "other-tenant")
	if err := conn.Invoke(crossCtx, "/contextdb.v1.ContextDB/Ping", map[string]any{}, &pingOut); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("cross-tenant gRPC err = %v, want PermissionDenied", err)
	}

	// 4. Dynamic API key lifecycle via /v1/admin/keys: create, authenticate, list redacted, revoke -> immediate reject.
	resp, created := doJSONRequest(t, ts, http.MethodPost, "/v1/admin/keys", adminJWT, map[string]any{
		"name":        "ci-agent",
		"permissions": []string{"read", "write"},
		"ttl_seconds": 3600,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create api key = %d body=%+v", resp.StatusCode, created)
	}
	rawKey, _ := created["key"].(string)
	recObj, _ := created["record"].(map[string]any)
	keyID, _ := recObj["id"].(string)
	if rawKey == "" || keyID == "" {
		t.Fatalf("expected raw key and id, got %+v", created)
	}

	// Dynamic key works across REST, GraphQL, and gRPC.
	if r, _ := doJSONRequest(t, ts, http.MethodGet, "/v1/ping", rawKey, nil); r.StatusCode != http.StatusOK {
		t.Fatalf("dynamic key REST = %d, want 200", r.StatusCode)
	}
	if r, _ := doJSONRequest(t, ts, http.MethodPost, "/graphql", rawKey, map[string]any{"query": "{ __typename }"}); r.StatusCode != http.StatusOK {
		t.Fatalf("dynamic key GraphQL = %d, want 200", r.StatusCode)
	}
	keyCtx := metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+rawKey)
	if err := conn.Invoke(keyCtx, "/contextdb.v1.ContextDB/Ping", map[string]any{}, &pingOut); err != nil {
		t.Fatalf("dynamic key gRPC failed: %v", err)
	}

	// List keys returns redacted records (no secret_hash or salt).
	resp, listOut := doJSONRequest(t, ts, http.MethodGet, "/v1/admin/keys", adminJWT, nil)
	if resp.StatusCode != http.StatusOK || listOut["count"].(float64) != 1 {
		t.Fatalf("list api keys = %d body=%+v", resp.StatusCode, listOut)
	}
	firstKey := listOut["keys"].([]any)[0].(map[string]any)
	if _, leaked := firstKey["secret_hash"]; leaked {
		t.Fatalf("secret_hash leaked in GET /v1/admin/keys: %+v", firstKey)
	}

	// Revoke key -> immediately rejected across REST, GraphQL, and gRPC.
	resp, revOut := doJSONRequest(t, ts, http.MethodDelete, "/v1/admin/keys/"+keyID, adminJWT, nil)
	if resp.StatusCode != http.StatusOK || revOut["revoked"] != true {
		t.Fatalf("revoke api key = %d body=%+v", resp.StatusCode, revOut)
	}
	if r, _ := doJSONRequest(t, ts, http.MethodGet, "/v1/ping", rawKey, nil); r.StatusCode != http.StatusForbidden {
		t.Fatalf("revoked key REST = %d, want 403", r.StatusCode)
	}
	if r, _ := doJSONRequest(t, ts, http.MethodPost, "/graphql", rawKey, map[string]any{"query": "{ __typename }"}); r.StatusCode != http.StatusForbidden {
		t.Fatalf("revoked key GraphQL = %d, want 403", r.StatusCode)
	}
	if err := conn.Invoke(keyCtx, "/contextdb.v1.ContextDB/Ping", map[string]any{}, &pingOut); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("revoked key gRPC err = %v, want PermissionDenied", err)
	}

	// 5. Backward compatibility with static CONTEXTDB_AUTH_TOKENS still works.
	if r, _ := doJSONRequest(t, ts, http.MethodGet, "/v1/admin/keys", "acme:admin:static-admin", nil); r.StatusCode != http.StatusOK {
		t.Fatalf("static token backward compat = %d, want 200", r.StatusCode)
	}
}
