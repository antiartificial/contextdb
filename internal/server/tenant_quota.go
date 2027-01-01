package server

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antiartificial/contextdb/internal/store"
)

const tenantQuotaKVPrefix = "quota:tenant:"

// TenantQuota defines per-tenant storage and QPS limits persisted in KVStore.
type TenantQuota struct {
	Tenant    string    `json:"tenant"`
	MaxNodes  int64     `json:"max_nodes,omitempty"`
	MaxBytes  int64     `json:"max_bytes,omitempty"`
	MaxQPS    float64   `json:"max_qps,omitempty"`
	Burst     int       `json:"burst,omitempty"`
	UpdatedAt time.Time `json:"updated_at,omitempty"`
	UpdatedBy string    `json:"updated_by,omitempty"`
}

// TenantUsage tracks live per-tenant metering counters.
type TenantUsage struct {
	Tenant             string    `json:"tenant"`
	NodesWritten       int64     `json:"nodes_written"`
	BytesStored        int64     `json:"bytes_stored"`
	RequestsTotal      int64     `json:"requests_total"`
	RateLimitedTotal   int64     `json:"rate_limited_total"`
	QuotaExceededTotal int64     `json:"quota_exceeded_total"`
	LastActiveAt       time.Time `json:"last_active_at,omitempty"`
}

// TenantQuotaManager enforces per-tenant QPS rate limits and storage caps.
type TenantQuotaManager struct {
	kv      store.KVStore
	mu      sync.Mutex
	buckets map[string]*tokenBucket
	usage   map[string]*TenantUsage
	nowFn   func() time.Time
}

// NewTenantQuotaManager creates a per-tenant quota manager over kv.
func NewTenantQuotaManager(kv store.KVStore) *TenantQuotaManager {
	return &TenantQuotaManager{
		kv:      kv,
		buckets: make(map[string]*tokenBucket),
		usage:   make(map[string]*TenantUsage),
		nowFn:   time.Now,
	}
}

// GetQuota loads the configured quota for tenant, or nil when unconstrained.
func (m *TenantQuotaManager) GetQuota(ctx context.Context, tenant string) (*TenantQuota, error) {
	if m == nil || m.kv == nil {
		return nil, nil
	}
	tenant = strings.TrimSpace(tenant)
	if tenant == "" {
		return nil, nil
	}
	raw, err := m.kv.Get(ctx, tenantQuotaKVPrefix+tenant)
	if err != nil || len(raw) == 0 {
		return nil, err
	}
	var q TenantQuota
	if err := json.Unmarshal(raw, &q); err != nil {
		return nil, fmt.Errorf("decode tenant quota: %w", err)
	}
	return &q, nil
}

// SetQuota persists a tenant's resource and QPS quota.
func (m *TenantQuotaManager) SetQuota(ctx context.Context, q TenantQuota) (*TenantQuota, error) {
	if m == nil || m.kv == nil {
		return nil, fmt.Errorf("kv store unavailable for tenant quotas")
	}
	q.Tenant = strings.TrimSpace(q.Tenant)
	if q.Tenant == "" {
		return nil, fmt.Errorf("tenant is required")
	}
	if q.MaxNodes < 0 || q.MaxBytes < 0 || q.MaxQPS < 0 || q.Burst < 0 {
		return nil, fmt.Errorf("quota limits must be non-negative")
	}
	q.UpdatedAt = m.nowFn().UTC()
	raw, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	if err := m.kv.Set(ctx, tenantQuotaKVPrefix+q.Tenant, raw, 0); err != nil {
		return nil, fmt.Errorf("persist tenant quota: %w", err)
	}
	// Reset token bucket so updated QPS takes effect immediately.
	m.mu.Lock()
	delete(m.buckets, q.Tenant)
	m.mu.Unlock()
	return &q, nil
}

// Usage returns a snapshot of the tenant's metered usage.
func (m *TenantQuotaManager) Usage(tenant string) TenantUsage {
	tenant = strings.TrimSpace(tenant)
	if m == nil || tenant == "" {
		return TenantUsage{Tenant: tenant}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.usage[tenant]; ok {
		return *u
	}
	return TenantUsage{Tenant: tenant}
}

func (m *TenantQuotaManager) usageLocked(tenant string) *TenantUsage {
	u, ok := m.usage[tenant]
	if !ok {
		u = &TenantUsage{Tenant: tenant}
		m.usage[tenant] = u
	}
	return u
}

// CheckAndMeter verifies QPS and storage caps for tenant and updates usage counters.
func (m *TenantQuotaManager) CheckAndMeter(ctx context.Context, tenant string, isWrite bool, payloadBytes int64) (int, int, string) {
	if m == nil || strings.TrimSpace(tenant) == "" {
		return http.StatusOK, 0, ""
	}
	q, err := m.GetQuota(ctx, tenant)
	if err != nil {
		return http.StatusOK, 0, ""
	}

	now := m.nowFn().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()

	u := m.usageLocked(tenant)
	u.RequestsTotal++
	u.LastActiveAt = now

	if q != nil && q.MaxQPS > 0 {
		burst := float64(q.Burst)
		if burst <= 0 {
			burst = math.Max(1, math.Ceil(q.MaxQPS*2))
		}
		b, ok := m.buckets[tenant]
		if !ok {
			b = &tokenBucket{tokens: burst, lastSeen: now}
			m.buckets[tenant] = b
		}
		if elapsed := now.Sub(b.lastSeen).Seconds(); elapsed > 0 {
			b.tokens = math.Min(burst, b.tokens+elapsed*q.MaxQPS)
			b.lastSeen = now
		}
		if b.tokens < 1.0 {
			u.RateLimitedTotal++
			retrySec := int(math.Ceil((1.0 - b.tokens) / q.MaxQPS))
			if retrySec < 1 {
				retrySec = 1
			}
			return http.StatusTooManyRequests, retrySec, "tenant QPS quota exceeded"
		}
		b.tokens -= 1.0
	}

	if isWrite && q != nil {
		if q.MaxNodes > 0 && u.NodesWritten+1 > q.MaxNodes {
			u.QuotaExceededTotal++
			return http.StatusForbidden, 0, fmt.Sprintf("tenant max_nodes quota (%d) exceeded", q.MaxNodes)
		}
		if payloadBytes < 0 {
			payloadBytes = 0
		}
		if q.MaxBytes > 0 && u.BytesStored+payloadBytes > q.MaxBytes {
			u.QuotaExceededTotal++
			return http.StatusForbidden, 0, fmt.Sprintf("tenant max_bytes quota (%d) exceeded", q.MaxBytes)
		}
		u.NodesWritten++
		u.BytesStored += payloadBytes
	}
	return http.StatusOK, 0, ""
}

func isWriteEndpoint(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	p := r.URL.Path
	return strings.HasSuffix(p, "/write") || strings.HasSuffix(p, "/ingest") || strings.HasSuffix(p, "/ingest-document")
}

// Middleware enforces per-tenant QPS and write storage quotas on API requests.
func (m *TenantQuotaManager) Middleware(next http.Handler) http.Handler {
	if m == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Never block admin quota management or health probes.
		if strings.HasPrefix(r.URL.Path, "/v1/admin/") || isPublicHealthPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		tenant := TenantFromContext(r.Context())
		if tenant == "" {
			next.ServeHTTP(w, r)
			return
		}
		status, retryAfter, reason := m.CheckAndMeter(r.Context(), tenant, isWriteEndpoint(r), r.ContentLength)
		if status != http.StatusOK {
			if retryAfter > 0 {
				w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			}
			writeError(w, status, fmt.Errorf("%s", reason))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *RESTServer) registerQuotaRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/admin/tenants/{id}/quota", s.handleGetTenantQuota)
	mux.HandleFunc("PUT /v1/admin/tenants/{id}/quota", s.handlePutTenantQuota)
	mux.HandleFunc("GET /v1/admin/tenants/{id}/usage", s.handleGetTenantUsage)
}

func (s *RESTServer) authorizeTenantQuotaTarget(w http.ResponseWriter, r *http.Request) (string, bool) {
	target := strings.TrimSpace(r.PathValue("id"))
	if target == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("tenant id is required"))
		return "", false
	}
	if caller := TenantFromContext(r.Context()); caller != "" && caller != target {
		writeError(w, http.StatusForbidden, fmt.Errorf("cannot access quota for another tenant"))
		return "", false
	}
	return target, true
}

func (s *RESTServer) handleGetTenantQuota(w http.ResponseWriter, r *http.Request) {
	tenant, ok := s.authorizeTenantQuotaTarget(w, r)
	if !ok {
		return
	}
	q, err := s.quotas.GetQuota(r.Context(), tenant)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if q == nil {
		writeJSON(w, http.StatusOK, map[string]any{"tenant": tenant, "configured": false, "quota": TenantQuota{Tenant: tenant}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tenant": tenant, "configured": true, "quota": q})
}

func (s *RESTServer) handlePutTenantQuota(w http.ResponseWriter, r *http.Request) {
	tenant, ok := s.authorizeTenantQuotaTarget(w, r)
	if !ok {
		return
	}
	var q TenantQuota
	if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	q.Tenant = tenant
	q.UpdatedBy = TokenFromContext(r.Context()).Raw
	saved, err := s.quotas.SetQuota(r.Context(), q)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tenant": tenant, "configured": true, "quota": saved})
}

func (s *RESTServer) handleGetTenantUsage(w http.ResponseWriter, r *http.Request) {
	tenant, ok := s.authorizeTenantQuotaTarget(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.quotas.Usage(tenant))
}
