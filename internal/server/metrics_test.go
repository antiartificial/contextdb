package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/antiartificial/contextdb/internal/observe"
)

func TestHTTPMetricsMiddlewareRecordsCountsAndLatency(t *testing.T) {
	reg := observe.NewRegistry()
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/bad", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	})
	mux.HandleFunc("/err", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})

	h := httpMetricsMiddleware(reg, mux)
	for _, path := range []string{"/ok", "/ok", "/bad", "/err"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		h.ServeHTTP(httptest.NewRecorder(), req)
	}

	var buf bytes.Buffer
	reg.WritePrometheusText(&buf)
	out := buf.String()
	for _, want := range []string{
		"contextdb_http_requests_total 4",
		"contextdb_http_requests_2xx_total 2",
		"contextdb_http_requests_4xx_total 1",
		"contextdb_http_requests_5xx_total 1",
		"contextdb_http_request_duration_us_count 4",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected Prometheus metrics to contain %q, got:\n%s", want, out)
		}
	}
}
