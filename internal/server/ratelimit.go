package server

import (
	"fmt"
	"math"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/antiartificial/contextdb/internal/observe"
)

type tokenBucket struct {
	tokens   float64
	lastSeen time.Time
}

// TenantRateLimiter enforces a per-tenant (or per-IP fallback) token-bucket
// request rate limit. Zero RPS disables rate limiting completely.
type TenantRateLimiter struct {
	rps   float64
	burst float64
	mu    sync.Mutex
	peers map[string]*tokenBucket
	drops *observe.Counter
}

// NewTenantRateLimiter constructs a rate limiter. Returns nil when rps <= 0.
func NewTenantRateLimiter(rps float64, burst int, reg *observe.Registry) *TenantRateLimiter {
	if rps <= 0 {
		return nil
	}
	if burst <= 0 {
		burst = int(math.Ceil(rps * 2))
		if burst < 1 {
			burst = 1
		}
	}
	var drops *observe.Counter
	if reg != nil {
		drops = reg.GetOrNewCounter("contextdb_http_rate_limited_total", "Total HTTP requests rejected with 429 by per-tenant rate limiter")
	}
	return &TenantRateLimiter{
		rps:   rps,
		burst: float64(burst),
		peers: make(map[string]*tokenBucket),
		drops: drops,
	}
}

// Allow consumes one token for key at now. Returns (allowed, retryAfterSeconds).
func (l *TenantRateLimiter) Allow(key string, now time.Time) (bool, int) {
	if l == nil {
		return true, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	// Evict stale idle buckets periodically when peer map grows.
	if len(l.peers) > 4096 {
		cutoff := now.Add(-10 * time.Minute)
		for k, b := range l.peers {
			if b.lastSeen.Before(cutoff) {
				delete(l.peers, k)
			}
		}
	}

	b, ok := l.peers[key]
	if !ok {
		b = &tokenBucket{tokens: l.burst, lastSeen: now}
		l.peers[key] = b
	}
	elapsed := now.Sub(b.lastSeen).Seconds()
	if elapsed > 0 {
		b.tokens = math.Min(l.burst, b.tokens+elapsed*l.rps)
		b.lastSeen = now
	}
	if b.tokens >= 1.0 {
		b.tokens -= 1.0
		return true, 0
	}
	deficit := 1.0 - b.tokens
	waitSec := int(math.Ceil(deficit / l.rps))
	if waitSec < 1 {
		waitSec = 1
	}
	return false, waitSec
}

// Middleware wraps next with per-tenant rate limiting.
func (l *TenantRateLimiter) Middleware(next http.Handler) http.Handler {
	if l == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := TenantFromContext(r.Context())
		if key == "" {
			host, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				host = r.RemoteAddr
			}
			key = "ip:" + host
		} else {
			key = "tenant:" + key
		}
		if ok, retryAfter := l.Allow(key, time.Now()); !ok {
			if l.drops != nil {
				l.drops.Inc()
			}
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			http.Error(w, `{"error":"rate limit exceeded"}`, http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func tracingMiddleware(tracer *observe.Tracer, next http.Handler) http.Handler {
	if tracer == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		traceID, parentSpanID, ok := observe.ParseTraceparent(r.Header.Get("traceparent"))
		if !ok {
			traceID = observe.NewTraceID()
			parentSpanID = ""
		}
		spanID := observe.NewSpanID()
		w.Header().Set("traceparent", fmt.Sprintf("00-%s-%s-01", traceID, spanID))

		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		end := time.Now()

		attrs := map[string]string{
			"http.method":      r.Method,
			"http.target":      r.URL.Path,
			"http.status_code": strconv.Itoa(rec.status),
		}
		if tenant := TenantFromContext(r.Context()); tenant != "" {
			attrs["contextdb.tenant"] = tenant
		}
		tracer.Record(observe.SpanRecord{
			TraceID:      traceID,
			SpanID:       spanID,
			ParentSpanID: parentSpanID,
			Name:         r.Method + " " + r.URL.Path,
			StartTime:    start,
			EndTime:      end,
			StatusCode:   rec.status,
			Attributes:   attrs,
		})
	})
}
