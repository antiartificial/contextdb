package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/antiartificial/contextdb/internal/store"
)

const (
	apiKeyRecordPrefix = "auth:apikey:"
	apiKeyIndexKey     = "auth:apikey:index"
)

// APIKeyRecord stores metadata and a salted SHA-256 hash of a dynamic API key.
// The raw secret is never persisted.
type APIKeyRecord struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Tenant      string       `json:"tenant"`
	Permissions []Permission `json:"permissions"`
	Prefix      string       `json:"prefix"`
	Salt        string       `json:"salt,omitempty"`
	SecretHash  string       `json:"secret_hash,omitempty"`
	CreatedAt   time.Time    `json:"created_at"`
	ExpiresAt   *time.Time   `json:"expires_at,omitempty"`
	RevokedAt   *time.Time   `json:"revoked_at,omitempty"`
	CreatedBy   string       `json:"created_by,omitempty"`
}

// Redacted returns a copy safe for API responses without salt or secret hash.
func (r APIKeyRecord) Redacted() APIKeyRecord {
	r.Salt = ""
	r.SecretHash = ""
	return r
}

// APIKeyStore manages rotatable, revocable API keys backed by store.KVStore
// (works transparently on Memory, BadgerDB, and PostgreSQL).
type APIKeyStore struct {
	kv    store.KVStore
	mu    sync.Mutex
	nowFn func() time.Time
}

// NewAPIKeyStore creates an API key store over kv.
func NewAPIKeyStore(kv store.KVStore) *APIKeyStore {
	return &APIKeyStore{kv: kv, nowFn: time.Now}
}

// Create issues a new API key for tenant and returns the one-time raw bearer secret
// alongside the redacted record.
func (s *APIKeyStore) Create(ctx context.Context, tenant, name string, perms []Permission, expiresAt *time.Time, createdBy string) (string, APIKeyRecord, error) {
	if s == nil || s.kv == nil {
		return "", APIKeyRecord{}, fmt.Errorf("api key store unavailable")
	}
	tenant = strings.TrimSpace(tenant)
	if tenant == "" {
		return "", APIKeyRecord{}, fmt.Errorf("tenant is required")
	}
	if len(perms) == 0 {
		perms = []Permission{PermRead}
	}
	for _, p := range perms {
		if p != PermRead && p != PermWrite && p != PermAdmin {
			return "", APIKeyRecord{}, fmt.Errorf("unknown permission %q", p)
		}
	}

	keyID, err := randomHex(8)
	if err != nil {
		return "", APIKeyRecord{}, fmt.Errorf("generate key id: %w", err)
	}
	secret, err := randomHex(24)
	if err != nil {
		return "", APIKeyRecord{}, fmt.Errorf("generate key secret: %w", err)
	}
	salt, err := randomHex(16)
	if err != nil {
		return "", APIKeyRecord{}, fmt.Errorf("generate key salt: %w", err)
	}

	rawKey := fmt.Sprintf("cdb_%s_%s", keyID, secret)
	rec := APIKeyRecord{
		ID:          keyID,
		Name:        strings.TrimSpace(name),
		Tenant:      tenant,
		Permissions: append([]Permission(nil), perms...),
		Prefix:      "cdb_" + keyID,
		Salt:        salt,
		SecretHash:  hashAPIKey(salt, rawKey),
		CreatedAt:   s.nowFn().UTC(),
		ExpiresAt:   expiresAt,
		CreatedBy:   createdBy,
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	rawRec, err := json.Marshal(rec)
	if err != nil {
		return "", APIKeyRecord{}, err
	}
	if err := s.kv.Set(ctx, apiKeyRecordPrefix+keyID, rawRec, 0); err != nil {
		return "", APIKeyRecord{}, fmt.Errorf("persist api key: %w", err)
	}
	if err := s.addIndexIDLocked(ctx, keyID); err != nil {
		return "", APIKeyRecord{}, err
	}
	return rawKey, rec.Redacted(), nil
}

// Authenticate validates a dynamic `cdb_<id>_<secret>` bearer key.
func (s *APIKeyStore) Authenticate(ctx context.Context, rawKey string) (Token, bool) {
	if s == nil || s.kv == nil || !strings.HasPrefix(rawKey, "cdb_") {
		return Token{}, false
	}
	parts := strings.SplitN(rawKey, "_", 3)
	if len(parts) != 3 || parts[1] == "" || parts[2] == "" {
		return Token{}, false
	}
	rawRec, err := s.kv.Get(ctx, apiKeyRecordPrefix+parts[1])
	if err != nil || len(rawRec) == 0 {
		return Token{}, false
	}
	var rec APIKeyRecord
	if err := json.Unmarshal(rawRec, &rec); err != nil {
		return Token{}, false
	}
	now := s.nowFn().UTC()
	if rec.RevokedAt != nil {
		return Token{}, false
	}
	if rec.ExpiresAt != nil && now.After(*rec.ExpiresAt) {
		return Token{}, false
	}
	gotHash := hashAPIKey(rec.Salt, rawKey)
	if len(gotHash) != len(rec.SecretHash) || subtle.ConstantTimeCompare([]byte(gotHash), []byte(rec.SecretHash)) != 1 {
		return Token{}, false
	}
	return Token{
		Tenant:      rec.Tenant,
		Permissions: rec.Permissions,
		Raw:         rec.Prefix,
	}, true
}

// List returns redacted API key records visible to tenant (all keys if tenant == "").
func (s *APIKeyStore) List(ctx context.Context, tenant string) ([]APIKeyRecord, error) {
	if s == nil || s.kv == nil {
		return nil, nil
	}
	s.mu.Lock()
	ids, err := s.loadIndexIDsLocked(ctx)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	out := make([]APIKeyRecord, 0, len(ids))
	for _, id := range ids {
		raw, err := s.kv.Get(ctx, apiKeyRecordPrefix+id)
		if err != nil || len(raw) == 0 {
			continue
		}
		var rec APIKeyRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			continue
		}
		if tenant != "" && rec.Tenant != tenant {
			continue
		}
		out = append(out, rec.Redacted())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// Revoke immediately revokes keyID if it belongs to tenant (or any tenant when tenant == "").
func (s *APIKeyStore) Revoke(ctx context.Context, tenant, keyID string) (APIKeyRecord, error) {
	if s == nil || s.kv == nil {
		return APIKeyRecord{}, fmt.Errorf("api key store unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	raw, err := s.kv.Get(ctx, apiKeyRecordPrefix+keyID)
	if err != nil || len(raw) == 0 {
		return APIKeyRecord{}, fmt.Errorf("api key %q not found", keyID)
	}
	var rec APIKeyRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return APIKeyRecord{}, err
	}
	if tenant != "" && rec.Tenant != tenant {
		return APIKeyRecord{}, fmt.Errorf("api key %q not found", keyID)
	}
	now := s.nowFn().UTC()
	rec.RevokedAt = &now
	updated, err := json.Marshal(rec)
	if err != nil {
		return APIKeyRecord{}, err
	}
	if err := s.kv.Set(ctx, apiKeyRecordPrefix+keyID, updated, 0); err != nil {
		return APIKeyRecord{}, err
	}
	return rec.Redacted(), nil
}

func (s *APIKeyStore) loadIndexIDsLocked(ctx context.Context) ([]string, error) {
	raw, err := s.kv.Get(ctx, apiKeyIndexKey)
	if err != nil || len(raw) == 0 {
		return nil, err
	}
	var ids []string
	if err := json.Unmarshal(raw, &ids); err != nil {
		return nil, err
	}
	return ids, nil
}

func (s *APIKeyStore) addIndexIDLocked(ctx context.Context, id string) error {
	ids, err := s.loadIndexIDsLocked(ctx)
	if err != nil {
		return err
	}
	for _, existing := range ids {
		if existing == id {
			return nil
		}
	}
	ids = append(ids, id)
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	return s.kv.Set(ctx, apiKeyIndexKey, raw, 0)
}

func hashAPIKey(salt, rawKey string) string {
	sum := sha256.Sum256([]byte(salt + ":" + rawKey))
	return hex.EncodeToString(sum[:])
}

func randomHex(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func (s *RESTServer) apiKeyStore() *APIKeyStore {
	_, _, kv, _ := s.db.Stores()
	return NewAPIKeyStore(kv)
}

func (s *RESTServer) registerAPIKeyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/admin/keys", s.handleCreateAPIKey)
	mux.HandleFunc("GET /v1/admin/keys", s.handleListAPIKeys)
	mux.HandleFunc("POST /v1/admin/keys/{id}/revoke", s.handleRevokeAPIKey)
	mux.HandleFunc("DELETE /v1/admin/keys/{id}", s.handleRevokeAPIKey)
}

func (s *RESTServer) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string       `json:"name"`
		Tenant      string       `json:"tenant"`
		Permissions []Permission `json:"permissions"`
		ExpiresAt   *time.Time   `json:"expires_at,omitempty"`
		TTLSeconds  int64        `json:"ttl_seconds,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	callerTenant := TenantFromContext(r.Context())
	tenant := strings.TrimSpace(req.Tenant)
	if callerTenant != "" {
		if tenant != "" && tenant != callerTenant {
			writeError(w, http.StatusForbidden, fmt.Errorf("cannot issue key for another tenant"))
			return
		}
		tenant = callerTenant
	}
	if tenant == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("tenant is required"))
		return
	}
	exp := req.ExpiresAt
	if exp == nil && req.TTLSeconds > 0 {
		t := time.Now().UTC().Add(time.Duration(req.TTLSeconds) * time.Second)
		exp = &t
	}
	rawKey, rec, err := s.apiKeyStore().Create(r.Context(), tenant, req.Name, req.Permissions, exp, TokenFromContext(r.Context()).Raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"key":    rawKey,
		"record": rec,
	})
}

func (s *RESTServer) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	tenant := TenantFromContext(r.Context())
	records, err := s.apiKeyStore().List(r.Context(), tenant)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": records, "count": len(records)})
}

func (s *RESTServer) handleRevokeAPIKey(w http.ResponseWriter, r *http.Request) {
	keyID := strings.TrimSpace(r.PathValue("id"))
	if keyID == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("key id is required"))
		return
	}
	tenant := TenantFromContext(r.Context())
	rec, err := s.apiKeyStore().Revoke(r.Context(), tenant, keyID)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true, "record": rec})
}
