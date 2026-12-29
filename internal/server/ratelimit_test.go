package server

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/antiartificial/contextdb/internal/observe"
)

func TestTenantRateLimiterIsolatesTenants(t *testing.T) {
	reg := observe.NewRegistry()
	limiter := NewTenantRateLimiter(1, 2, reg)
	if limiter == nil {
		t.Fatal("expected active limiter")
	}

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	h := TenantMiddleware(limiter.Middleware(okHandler))

	// Tenant A consumes burst (2) and hits 429 on request #3.
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/v1/ping", nil)
		req.Header.Set("X-Tenant-ID", "tenant-a")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("tenant-a req %d = %d, want 200", i+1, w.Code)
		}
	}
	req3 := httptest.NewRequest(http.MethodGet, "/v1/ping", nil)
	req3.Header.Set("X-Tenant-ID", "tenant-a")
	w3 := httptest.NewRecorder()
	h.ServeHTTP(w3, req3)
	if w3.Code != http.StatusTooManyRequests {
		t.Fatalf("tenant-a req 3 = %d, want 429", w3.Code)
	}
	if w3.Header().Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on 429")
	}

	// Tenant B must remain completely unaffected by Tenant A saturation.
	reqB := httptest.NewRequest(http.MethodGet, "/v1/ping", nil)
	reqB.Header.Set("X-Tenant-ID", "tenant-b")
	wB := httptest.NewRecorder()
	h.ServeHTTP(wB, reqB)
	if wB.Code != http.StatusOK {
		t.Fatalf("tenant-b req = %d, want 200 (must not be starved by tenant-a)", wB.Code)
	}

	// Concurrent race check.
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/v1/ping", nil)
			if id%2 == 0 {
				req.Header.Set("X-Tenant-ID", "tenant-a")
			} else {
				req.Header.Set("X-Tenant-ID", "tenant-c")
			}
			h.ServeHTTP(httptest.NewRecorder(), req)
		}(i)
	}
	wg.Wait()
}
