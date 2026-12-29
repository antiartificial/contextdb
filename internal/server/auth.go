package server

import (
	"context"
	"fmt"
	"strings"
)

// Permission represents a single access permission level.
type Permission string

const (
	// PermRead allows read operations (retrieve, get node, walk).
	PermRead Permission = "read"

	// PermWrite allows write operations (write, ingest, label source).
	PermWrite Permission = "write"

	// PermAdmin allows administrative operations (manage tenants, snapshots).
	PermAdmin Permission = "admin"
)

// Token holds parsed authentication information extracted from a request.
type Token struct {
	// Tenant is the tenant identifier from the token.
	Tenant string

	// Permissions is the set of permissions granted by this token.
	Permissions []Permission

	// Raw is the original token string.
	Raw string
}

// HasPermission reports whether the token includes the given permission.
func (t Token) HasPermission(p Permission) bool {
	for _, perm := range t.Permissions {
		if perm == p {
			return true
		}
		// admin implies all permissions
		if perm == PermAdmin {
			return true
		}
	}
	return false
}

// tokenKey is the context key for the parsed auth token.
type tokenKey struct{}

// TokenFromContext extracts the auth Token from the context.
// Returns a zero Token if none is present.
func TokenFromContext(ctx context.Context) Token {
	if v, ok := ctx.Value(tokenKey{}).(Token); ok {
		return v
	}
	return Token{}
}

// withToken returns a context with the auth token set.
func withToken(ctx context.Context, tok Token) context.Context {
	return context.WithValue(ctx, tokenKey{}, tok)
}

// ParseToken parses a raw token string in the format "tenant:perm1,perm2:secret".
// The tenant and secret fields are required; permissions default to ["read"]
// if the permissions segment is empty.
func ParseToken(raw string) (Token, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Token{}, fmt.Errorf("empty token")
	}

	parts := strings.SplitN(raw, ":", 3)
	if len(parts) < 3 {
		return Token{}, fmt.Errorf("invalid token format: expected tenant:permissions:secret")
	}

	tenant := parts[0]
	if tenant == "" {
		return Token{}, fmt.Errorf("invalid token: empty tenant")
	}

	secret := parts[2]
	if secret == "" {
		return Token{}, fmt.Errorf("invalid token: empty secret")
	}

	// Parse permissions
	var perms []Permission
	if parts[1] != "" {
		for _, p := range strings.Split(parts[1], ",") {
			p = strings.TrimSpace(p)
			switch Permission(p) {
			case PermRead, PermWrite, PermAdmin:
				perms = append(perms, Permission(p))
			default:
				return Token{}, fmt.Errorf("unknown permission: %q", p)
			}
		}
	}
	if len(perms) == 0 {
		perms = []Permission{PermRead}
	}

	return Token{
		Tenant:      tenant,
		Permissions: perms,
		Raw:         raw,
	}, nil
}
