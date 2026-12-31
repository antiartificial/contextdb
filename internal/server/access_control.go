package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// TokenRegistry is opt-in authentication supporting static tokens, OIDC/JWT
// (JWKS) verification, and dynamic revocable API keys.
type TokenRegistry struct {
	tokens  []Token
	oidc    *OIDCVerifier
	apiKeys *APIKeyStore
}

// WithOIDC attaches a JWKS-backed OIDC/JWT verifier to the registry.
func (r *TokenRegistry) WithOIDC(v *OIDCVerifier) *TokenRegistry {
	if r == nil {
		r = &TokenRegistry{}
	}
	r.oidc = v
	return r
}

// WithAPIKeyStore attaches a dynamic KV-backed API key store to the registry.
func (r *TokenRegistry) WithAPIKeyStore(s *APIKeyStore) *TokenRegistry {
	if r == nil {
		r = &TokenRegistry{}
	}
	r.apiKeys = s
	return r
}

func NewTokenRegistry(raw string) (*TokenRegistry, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return nil, fmt.Errorf("auth tokens must be a JSON array: %w", err)
	}
	if len(values) == 0 {
		return nil, fmt.Errorf("auth token registry is empty")
	}
	r := &TokenRegistry{}
	for _, v := range values {
		t, err := ParseToken(v)
		if err != nil {
			return nil, fmt.Errorf("invalid configured token: %w", err)
		}
		r.tokens = append(r.tokens, t)
	}
	return r, nil
}

func (r *TokenRegistry) GRPCInterceptor() grpc.UnaryServerInterceptor {
	if r == nil {
		return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
			return h(ctx, req)
		}
	}
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		md, _ := metadata.FromIncomingContext(ctx)
		v := md.Get("authorization")
		if len(v) == 0 || !strings.HasPrefix(v[0], "Bearer ") {
			return nil, status.Error(codes.Unauthenticated, "unauthorized")
		}
		tok, ok := r.authenticate(ctx, strings.TrimPrefix(v[0], "Bearer "))
		if !ok {
			return nil, status.Error(codes.PermissionDenied, "forbidden")
		}
		if tenant := md.Get("x-tenant-id"); len(tenant) > 0 && tenant[0] != tok.Tenant {
			return nil, status.Error(codes.PermissionDenied, "tenant mismatch")
		}
		needed := grpcPermission(info.FullMethod)
		if !tok.HasPermission(needed) {
			return nil, status.Error(codes.PermissionDenied, "forbidden")
		}
		return h(withTenant(withToken(ctx, tok), tok.Tenant), req)
	}
}
func grpcPermission(method string) Permission {
	name := method[strings.LastIndex(method, "/")+1:]
	switch name {
	case "Retrieve", "Ping", "StreamRetrieve", "WatchEvents":
		return PermRead
	case "Write", "IngestText", "LabelSource", "ValidateClaim", "RefuteClaim", "MarkUseful", "MarkStale":
		return PermWrite
	default:
		return PermAdmin
	}
}
func (r *TokenRegistry) GRPCStreamInterceptor() grpc.StreamServerInterceptor {
	if r == nil {
		return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, h grpc.StreamHandler) error {
			return h(srv, ss)
		}
	}
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, h grpc.StreamHandler) error {
		md, _ := metadata.FromIncomingContext(ss.Context())
		v := md.Get("authorization")
		if len(v) == 0 || !strings.HasPrefix(v[0], "Bearer ") {
			return status.Error(codes.Unauthenticated, "unauthorized")
		}
		tok, ok := r.authenticate(ss.Context(), strings.TrimPrefix(v[0], "Bearer "))
		if !ok {
			return status.Error(codes.PermissionDenied, "forbidden")
		}
		if tenant := md.Get("x-tenant-id"); len(tenant) > 0 && tenant[0] != tok.Tenant {
			return status.Error(codes.PermissionDenied, "tenant mismatch")
		}
		if !tok.HasPermission(grpcPermission(info.FullMethod)) {
			return status.Error(codes.PermissionDenied, "forbidden")
		}
		return h(srv, &authStream{ServerStream: ss, ctx: withTenant(withToken(ss.Context(), tok), tok.Tenant)})
	}
}

type authStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *authStream) Context() context.Context { return s.ctx }
func (r *TokenRegistry) authenticate(ctx context.Context, raw string) (Token, bool) {
	for _, t := range r.tokens {
		if len(raw) == len(t.Raw) && subtle.ConstantTimeCompare([]byte(raw), []byte(t.Raw)) == 1 {
			return t, true
		}
	}
	if r.apiKeys != nil && strings.HasPrefix(raw, "cdb_") {
		if tok, ok := r.apiKeys.Authenticate(ctx, raw); ok {
			return tok, true
		}
	}
	if r.oidc != nil && strings.Count(raw, ".") == 2 {
		if tok, err := r.oidc.Verify(ctx, raw); err == nil {
			return tok, true
		}
	}
	return Token{}, false
}

func isPublicHealthPath(path string) bool {
	return path == "/health" || path == "/healthz" || path == "/readyz"
}

func isPublicAdminShell(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	p := r.URL.Path
	return p == "/admin" || p == "/admin/" || p == "/admin/debugger" || strings.HasPrefix(p, "/admin/assets/")
}

func namespaceRoute(p string) (string, bool) {
	const prefix = "/v1/namespaces/"
	if !strings.HasPrefix(p, prefix) {
		return "", false
	}
	rest := p[len(prefix):]
	idx := strings.IndexByte(rest, '/')
	if idx < 0 || idx+1 >= len(rest) {
		return "", false
	}
	return rest[idx+1:], true
}

func requiredPermission(r *http.Request) Permission {
	p := r.URL.Path
	if p == "/admin" || p == "/admin/" || strings.HasPrefix(p, "/admin/") || strings.HasPrefix(p, "/v1/admin/") {
		return PermAdmin
	}
	if p == "/metrics" || strings.HasPrefix(p, "/debug/") {
		return PermAdmin
	}
	if p == "/graphql" || p == "/v1/gdpr/certificates/verify" || p == "/v1/views/retrieve" {
		return PermRead
	}
	if route, ok := namespaceRoute(p); ok {
		// Operational/admin namespace routes require PermAdmin.
		if route == "review/handoff-webhooks/deliver" ||
			route == "review/handoff-webhooks/retry" ||
			route == "acquisition/execute" ||
			(route == "policy" && r.Method == http.MethodPut) ||
			strings.HasPrefix(route, "acquisition/review/") ||
			strings.HasPrefix(route, "review/worker/") ||
			strings.HasPrefix(route, "recovery/") ||
			strings.HasPrefix(route, "gdpr/") {
			return PermAdmin
		}
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			return PermRead
		}
		// Read-only POST query routes require PermRead.
		if r.Method == http.MethodPost {
			if route == "retrieve" ||
				route == "rank/explain" ||
				route == "gaps" ||
				route == "acquisition/plan" ||
				route == "review/handoff-webhooks/plan" ||
				strings.HasPrefix(route, "consensus/") ||
				(strings.HasPrefix(route, "branches/") && strings.HasSuffix(route, "/retrieve")) ||
				route == "query" {
				return PermRead
			}
		}
		return PermWrite
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return PermRead
	}
	return PermWrite
}
func (r *TokenRegistry) Middleware(next http.Handler) http.Handler {
	if r == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if isPublicHealthPath(q.URL.Path) || isPublicAdminShell(q) {
			next.ServeHTTP(w, q)
			return
		}
		auth := q.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "Bearer ") {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		tok, ok := r.authenticate(q.Context(), strings.TrimPrefix(auth, "Bearer "))
		if !ok || !tok.HasPermission(requiredPermission(q)) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if supplied := q.Header.Get("X-Tenant-ID"); supplied != "" && supplied != tok.Tenant {
			http.Error(w, "tenant mismatch", http.StatusForbidden)
			return
		}
		ctx := withTenant(withToken(q.Context(), tok), tok.Tenant)
		next.ServeHTTP(w, q.WithContext(ctx))
	})
}
