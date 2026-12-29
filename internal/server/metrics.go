package server

import (
	"net/http"
	"time"

	"github.com/antiartificial/contextdb/internal/observe"
)

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func httpMetricsMiddleware(reg *observe.Registry, next http.Handler) http.Handler {
	if reg == nil {
		return next
	}
	total := reg.GetOrNewCounter("contextdb_http_requests_total", "Total REST and GraphQL HTTP requests handled")
	c2xx := reg.GetOrNewCounter("contextdb_http_requests_2xx_total", "Total HTTP 2xx responses")
	c4xx := reg.GetOrNewCounter("contextdb_http_requests_4xx_total", "Total HTTP 4xx responses")
	c5xx := reg.GetOrNewCounter("contextdb_http_requests_5xx_total", "Total HTTP 5xx responses")
	dur := reg.GetOrNewHistogram("contextdb_http_request_duration_us", "HTTP request duration in microseconds", observe.DefaultLatencyBuckets)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		dur.ObserveDuration(time.Since(start))
		total.Inc()
		switch {
		case rec.status >= 500:
			c5xx.Inc()
		case rec.status >= 400:
			c4xx.Inc()
		case rec.status >= 200 && rec.status < 300:
			c2xx.Inc()
		}
	})
}
