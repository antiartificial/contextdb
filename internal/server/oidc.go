package server

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

// OIDCConfig configures OIDC/JWT verification against a remote JWKS endpoint.
type OIDCConfig struct {
	Issuer           string
	Audience         string
	JWKSURL          string
	TenantClaim      string
	PermissionsClaim string
	CacheTTL         time.Duration
	ClockSkew        time.Duration
	HTTPClient       *http.Client
}

// Enabled reports whether OIDC verification is configured.
func (c OIDCConfig) Enabled() bool {
	return strings.TrimSpace(c.JWKSURL) != "" || strings.TrimSpace(c.Issuer) != ""
}

func (c OIDCConfig) withDefaults() OIDCConfig {
	if strings.TrimSpace(c.TenantClaim) == "" {
		c.TenantClaim = "tenant"
	}
	if strings.TrimSpace(c.PermissionsClaim) == "" {
		c.PermissionsClaim = "permissions"
	}
	if c.CacheTTL <= 0 {
		c.CacheTTL = 5 * time.Minute
	}
	if c.ClockSkew < 0 {
		c.ClockSkew = 0
	}
	if c.HTTPClient == nil {
		c.HTTPClient = &http.Client{Timeout: 10 * time.Second}
	}
	if strings.TrimSpace(c.JWKSURL) == "" && strings.TrimSpace(c.Issuer) != "" {
		c.JWKSURL = strings.TrimRight(strings.TrimSpace(c.Issuer), "/") + "/.well-known/jwks.json"
	}
	return c
}

type jwkDocument struct {
	Keys []jwkKey `json:"keys"`
}

type jwkKey struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

// OIDCVerifier verifies RS256 and ES256 JWTs against a cached JWKS key set.
type OIDCVerifier struct {
	cfg        OIDCConfig
	mu         sync.RWMutex
	keys       map[string]crypto.PublicKey
	fetchedAt  time.Time
	lastForced time.Time
	nowFn      func() time.Time
}

// NewOIDCVerifier constructs a JWKS-backed JWT verifier.
func NewOIDCVerifier(cfg OIDCConfig) (*OIDCVerifier, error) {
	cfg = cfg.withDefaults()
	if strings.TrimSpace(cfg.JWKSURL) == "" {
		return nil, fmt.Errorf("oidc requires jwks_url or issuer")
	}
	return &OIDCVerifier{
		cfg:   cfg,
		keys:  make(map[string]crypto.PublicKey),
		nowFn: time.Now,
	}, nil
}

// Verify validates a compact JWS bearer token and extracts tenant and permissions.
func (v *OIDCVerifier) Verify(ctx context.Context, raw string) (Token, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return Token{}, fmt.Errorf("invalid jwt format")
	}
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Token{}, fmt.Errorf("decode jwt header: %w", err)
	}
	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
		Typ string `json:"typ"`
	}
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return Token{}, fmt.Errorf("parse jwt header: %w", err)
	}
	if header.Alg != "RS256" && header.Alg != "ES256" {
		return Token{}, fmt.Errorf("unsupported jwt alg %q", header.Alg)
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Token{}, fmt.Errorf("decode jwt payload: %w", err)
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Token{}, fmt.Errorf("decode jwt signature: %w", err)
	}

	pubKey, err := v.resolveKey(ctx, header.Kid)
	if err != nil {
		return Token{}, err
	}

	signingInput := []byte(parts[0] + "." + parts[1])
	if err := verifyJWTSignature(header.Alg, pubKey, signingInput, sigBytes); err != nil {
		return Token{}, err
	}

	var claims map[string]any
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return Token{}, fmt.Errorf("parse jwt claims: %w", err)
	}
	if err := v.validateStandardClaims(claims); err != nil {
		return Token{}, err
	}

	tenant, ok := claims[v.cfg.TenantClaim].(string)
	tenant = strings.TrimSpace(tenant)
	if !ok || tenant == "" {
		return Token{}, fmt.Errorf("missing required tenant claim %q", v.cfg.TenantClaim)
	}

	perms, err := extractPermissionsClaim(claims[v.cfg.PermissionsClaim])
	if err != nil {
		return Token{}, err
	}
	return Token{
		Tenant:      tenant,
		Permissions: perms,
		Raw:         "jwt:" + header.Kid,
	}, nil
}

func (v *OIDCVerifier) validateStandardClaims(claims map[string]any) error {
	now := v.nowFn().Unix()
	skew := int64(v.cfg.ClockSkew.Seconds())

	expVal, hasExp := claimUnixTime(claims["exp"])
	if !hasExp {
		return fmt.Errorf("jwt missing required exp claim")
	}
	if now-skew > expVal {
		return fmt.Errorf("jwt expired")
	}
	if nbfVal, hasNbf := claimUnixTime(claims["nbf"]); hasNbf && now+skew < nbfVal {
		return fmt.Errorf("jwt not yet valid")
	}
	if iss := strings.TrimSpace(v.cfg.Issuer); iss != "" {
		gotIss, _ := claims["iss"].(string)
		if gotIss != iss {
			return fmt.Errorf("jwt issuer mismatch")
		}
	}
	if aud := strings.TrimSpace(v.cfg.Audience); aud != "" {
		if !audienceMatches(claims["aud"], aud) {
			return fmt.Errorf("jwt audience mismatch")
		}
	}
	return nil
}

func claimUnixTime(v any) (int64, bool) {
	switch n := v.(type) {
	case float64:
		return int64(n), true
	case int64:
		return n, true
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	default:
		return 0, false
	}
}

func audienceMatches(raw any, want string) bool {
	switch a := raw.(type) {
	case string:
		return a == want
	case []any:
		for _, item := range a {
			if s, ok := item.(string); ok && s == want {
				return true
			}
		}
	}
	return false
}

func extractPermissionsClaim(raw any) ([]Permission, error) {
	var rawList []string
	switch v := raw.(type) {
	case nil:
		return []Permission{PermRead}, nil
	case string:
		for _, tok := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' }) {
			if tok != "" {
				rawList = append(rawList, tok)
			}
		}
	case []any:
		for _, item := range v {
			s, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("invalid permission claim entry")
			}
			rawList = append(rawList, strings.TrimSpace(s))
		}
	default:
		return nil, fmt.Errorf("unsupported permissions claim type")
	}
	if len(rawList) == 0 {
		return []Permission{PermRead}, nil
	}
	perms := make([]Permission, 0, len(rawList))
	for _, p := range rawList {
		switch Permission(p) {
		case PermRead, PermWrite, PermAdmin:
			perms = append(perms, Permission(p))
		default:
			return nil, fmt.Errorf("unknown jwt permission %q", p)
		}
	}
	return perms, nil
}

func (v *OIDCVerifier) resolveKey(ctx context.Context, kid string) (crypto.PublicKey, error) {
	v.mu.RLock()
	expired := v.fetchedAt.IsZero() || v.nowFn().Sub(v.fetchedAt) > v.cfg.CacheTTL
	key, found := v.lookupLocked(kid)
	v.mu.RUnlock()
	if found && !expired {
		return key, nil
	}

	// Refresh cache (with 10s cooldown for unknown-kid misses when cache is fresh).
	if err := v.refreshKeys(ctx, !expired); err != nil {
		if found {
			return key, nil
		}
		return nil, err
	}

	v.mu.RLock()
	defer v.mu.RUnlock()
	key, found = v.lookupLocked(kid)
	if !found {
		return nil, fmt.Errorf("unknown jwks kid %q", kid)
	}
	return key, nil
}

func (v *OIDCVerifier) lookupLocked(kid string) (crypto.PublicKey, bool) {
	if kid != "" {
		k, ok := v.keys[kid]
		return k, ok
	}
	if len(v.keys) == 1 {
		for _, k := range v.keys {
			return k, true
		}
	}
	return nil, false
}

func (v *OIDCVerifier) refreshKeys(ctx context.Context, rateLimitMiss bool) error {
	v.mu.Lock()
	if rateLimitMiss && !v.lastForced.IsZero() && v.nowFn().Sub(v.lastForced) < 10*time.Second {
		v.mu.Unlock()
		return fmt.Errorf("jwks refresh rate limited")
	}
	v.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.cfg.JWKSURL, nil)
	if err != nil {
		return fmt.Errorf("build jwks request: %w", err)
	}
	resp, err := v.cfg.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("fetch jwks: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("fetch jwks status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read jwks: %w", err)
	}
	var doc jwkDocument
	if err := json.Unmarshal(body, &doc); err != nil {
		return fmt.Errorf("parse jwks: %w", err)
	}

	parsed := make(map[string]crypto.PublicKey, len(doc.Keys))
	for i, k := range doc.Keys {
		pub, err := parseJWK(k)
		if err != nil {
			continue
		}
		kid := k.Kid
		if kid == "" {
			kid = fmt.Sprintf("_key_%d", i)
		}
		parsed[kid] = pub
	}
	if len(parsed) == 0 {
		return fmt.Errorf("jwks contains no usable signing keys")
	}

	now := v.nowFn()
	v.mu.Lock()
	v.keys = parsed
	v.fetchedAt = now
	if rateLimitMiss {
		v.lastForced = now
	}
	v.mu.Unlock()
	return nil
}

func parseJWK(k jwkKey) (crypto.PublicKey, error) {
	switch k.Kty {
	case "RSA":
		nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			return nil, err
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil {
			return nil, err
		}
		n := new(big.Int).SetBytes(nBytes)
		e := int(new(big.Int).SetBytes(eBytes).Int64())
		if n.Sign() <= 0 || e <= 0 {
			return nil, fmt.Errorf("invalid rsa jwk")
		}
		return &rsa.PublicKey{N: n, E: e}, nil
	case "EC":
		if k.Crv != "P-256" {
			return nil, fmt.Errorf("unsupported ec curve %q", k.Crv)
		}
		xBytes, err := base64.RawURLEncoding.DecodeString(k.X)
		if err != nil {
			return nil, err
		}
		yBytes, err := base64.RawURLEncoding.DecodeString(k.Y)
		if err != nil {
			return nil, err
		}
		x := new(big.Int).SetBytes(xBytes)
		y := new(big.Int).SetBytes(yBytes)
		curve := elliptic.P256()
		if !curve.IsOnCurve(x, y) {
			return nil, fmt.Errorf("ec point not on P-256")
		}
		return &ecdsa.PublicKey{Curve: curve, X: x, Y: y}, nil
	default:
		return nil, fmt.Errorf("unsupported jwk kty %q", k.Kty)
	}
}

func verifyJWTSignature(alg string, pub crypto.PublicKey, signingInput, sig []byte) error {
	digest := sha256.Sum256(signingInput)
	switch alg {
	case "RS256":
		rsaPub, ok := pub.(*rsa.PublicKey)
		if !ok {
			return fmt.Errorf("key type mismatch for RS256")
		}
		return rsa.VerifyPKCS1v15(rsaPub, crypto.SHA256, digest[:], sig)
	case "ES256":
		ecPub, ok := pub.(*ecdsa.PublicKey)
		if !ok {
			return fmt.Errorf("key type mismatch for ES256")
		}
		if len(sig) != 64 {
			return fmt.Errorf("invalid ES256 signature length")
		}
		r := new(big.Int).SetBytes(sig[:32])
		s := new(big.Int).SetBytes(sig[32:])
		if !ecdsa.Verify(ecPub, digest[:], r, s) {
			return fmt.Errorf("invalid ES256 signature")
		}
		return nil
	default:
		return fmt.Errorf("unsupported jwt alg %q", alg)
	}
}
